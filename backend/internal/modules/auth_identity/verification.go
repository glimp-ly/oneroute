package authidentity

import (
	"context"
	"path"
	"strings"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
	"github.com/glimp-ly/oneroute/backend/internal/shared/storage"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Service) uploads(ctx context.Context, docs []document) ([]*storage.PresignedUploadResult, error) {
	if len(docs) == 0 || len(docs) > 10 {
		return nil, httpx.BadRequest("Se requieren documentos.")
	}
	results := make([]*storage.PresignedUploadResult, 0, len(docs))
	for _, d := range docs {
		if d.Tipo == "" {
			return nil, httpx.BadRequest("Tipo de documento requerido.")
		}
		result, err := s.sign(ctx, storage.BucketTargetPrivate, d.upload)
		if err != nil {
			return nil, err
		}
		results = append(results, result)
	}
	return results, nil
}

func isValidPeruvianDNI(raw string) (string, bool) {
	clean := strings.TrimSpace(raw)
	if len(clean) != 8 {
		return "", false
	}
	for i := 0; i < len(clean); i++ {
		if clean[i] < '0' || clean[i] > '9' {
			return "", false
		}
	}
	return clean, true
}

func (s *Service) submitDNI(ctx context.Context, p identityRequest) (any, error) {
	if p.Tipo != "" && p.Tipo != "DNI" {
		return nil, httpx.BadRequest("Tipo de documento invalido.")
	}
	cleanDNI, ok := isValidPeruvianDNI(p.Numero)
	if !ok {
		return nil, httpx.BadRequest("Ingresa un numero de DNI valido de 8 digitos.")
	}
	p.Numero = cleanDNI
	user, _ := auth.UserIDFromContext(ctx)
	var result *providers.IdentityVerificationResult
	if s.identity != nil {
		var err error
		result, err = s.identity.Verify(ctx, providers.IdentityVerificationRequest{UserID: user, DocumentType: "DNI", DocumentNumber: cleanDNI, CountryCode: "PE"})
		if err != nil {
			return nil, err
		}
	} else {
		result = &providers.IdentityVerificationResult{
			Provider:  "manual_review",
			Reference: "MANUAL-" + uuid.NewString(),
			Status:    "en_revision",
		}
	}
	files, err := s.uploads(ctx, p.Documentos)
	if err != nil {
		return nil, err
	}
	out := applicationResult{Estado: result.Status, Documentos: files}
	err = db.WithTx(ctx, s.repo.pool, func(tx pgx.Tx) error {
		return saveVerification(ctx, tx, user, p, result, files, &out.ID)
	})
	return out, err
}

func (p decision) validate() error {
	if p.Estado != "aprobado" && p.Estado != "rechazado" {
		return httpx.BadRequest("Decision invalida.")
	}
	return nil
}

func (s *Service) reviewDNI(ctx context.Context, p decision) (any, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	id, err := uuid.Parse(chi.URLParamFromCtx(ctx, "id"))
	if err != nil {
		return nil, httpx.BadRequest("Identificador invalido.")
	}
	actor, _ := auth.UserIDFromContext(ctx)
	isAdmin, err := s.repo.userHasRole(ctx, s.repo.pool, actor, "admin")
	if err != nil {
		return nil, err
	}
	err = db.WithTx(ctx, s.repo.pool, func(tx pgx.Tx) error {
		return setVerificationDecision(ctx, tx, id, actor, isAdmin, p)
	})
	if err != nil {
		return nil, err
	}
	_, _, _, _ = s.dispatchQueuedWork(ctx)
	return nil, nil
}

func downloadFilenameForDoc(id uuid.UUID, objectKey string) string {
	ext := strings.ToLower(path.Ext(strings.ReplaceAll(strings.TrimSpace(objectKey), "\\", "/")))
	if ext == "." {
		ext = ""
	}
	return id.String() + ext
}

func (s *Service) signDownloads(ctx context.Context, docs []docStatus) error {
	for i := range docs {
		if s.storage == nil {
			return unavailable()
		}
		filename := downloadFilenameForDoc(docs[i].ID, docs[i].URL)
		url, err := s.storage.GeneratePresignedDownloadURL(ctx, docs[i].URL, filename, 3*time.Minute)
		if err != nil {
			return err
		}
		docs[i].URL = url
	}
	return nil
}

func (s *Service) dniStatus(ctx context.Context) (any, error) {
	user, _ := auth.UserIDFromContext(ctx)
	status, err := s.repo.dniStatus(ctx, user)
	if err != nil || status == nil {
		return nil, err
	}
	err = s.signDownloads(ctx, status.Documentos)
	return status, err
}
