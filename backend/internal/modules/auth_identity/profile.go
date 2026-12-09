package authidentity

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/storage"
	"github.com/google/uuid"
)

func (s *Service) sign(ctx context.Context, target storage.BucketTarget, file upload) (*storage.PresignedUploadResult, error) {
	if s.storage == nil {
		return nil, unavailable()
	}
	user, _ := auth.UserIDFromContext(ctx)
	result, err := s.storage.GeneratePresignedUploadURL(ctx, storage.PresignedUploadRequest{Target: target, Prefix: user.String(), ContentType: file.Mime, ContentLength: file.Size})
	if errors.Is(err, storage.ErrUnsupportedContentType) || errors.Is(err, storage.ErrInvalidContentLength) || errors.Is(err, storage.ErrFileTooLarge) {
		return nil, httpx.BadRequest("Tipo o tamano de archivo invalido.")
	}
	return result, err
}

var departmentCode = regexp.MustCompile(`^(0[1-9]|1[0-9]|2[0-5])$`)

func validateProfilePatch(p *profilePatch) error {
	if p.Nombres != nil {
		name := strings.TrimSpace(*p.Nombres)
		if name == "" || utf8.RuneCountInString(name) > 120 {
			return httpx.BadRequest("Ingresa un nombre de hasta 120 caracteres.")
		}
		p.Nombres = &name
	}
	if p.Apellidos != nil {
		lastName := strings.TrimSpace(*p.Apellidos)
		if utf8.RuneCountInString(lastName) > 120 {
			return httpx.BadRequest("Ingresa un apellido de hasta 120 caracteres.")
		}
		p.Apellidos = &lastName
	}
	if p.Telefono != nil && strings.TrimSpace(*p.Telefono) == "" {
		return httpx.BadRequest("El teléfono no puede estar vacío.")
	}
	if p.Departamento != nil && (p.Nombres == nil || !departmentCode.MatchString(*p.Departamento)) {
		return httpx.BadRequest("Ingresa tu nombre y selecciona un departamento válido.")
	}
	return nil
}

func (s *Service) patchProfile(ctx context.Context, p profilePatch) (any, error) {
	if err := validateProfilePatch(&p); err != nil {
		return nil, err
	}
	user, _ := auth.UserIDFromContext(ctx)
	var photo *string
	var signed *storage.PresignedUploadResult
	var err error
	if p.Foto != nil {
		signed, err = s.sign(ctx, storage.BucketTargetPublic, *p.Foto)
		if err != nil {
			return nil, err
		}
		photo = &signed.PublicURL
	}
	err = s.repo.updateProfile(ctx, user, p, photo)
	return signed, err
}

func (s *Service) addContact(ctx context.Context, fields contactFields) (any, error) {
	return s.saveContact(ctx, uuid.Nil, fields)
}

func (s *Service) patchContact(ctx context.Context, p contactPatch) (any, error) {
	if p.ID == uuid.Nil {
		return nil, httpx.BadRequest("Se requiere id de contacto.")
	}
	return s.saveContact(ctx, p.ID, p.contactFields)
}

func (s *Service) saveContact(ctx context.Context, id uuid.UUID, c contactFields) (any, error) {
	for _, v := range []*string{c.Nombre, c.Telefono} {
		if (id == uuid.Nil && v == nil) || (v != nil && strings.TrimSpace(*v) == "") {
			return nil, httpx.BadRequest("Nombre y telefono obligatorios.")
		}
	}
	user, _ := auth.UserIDFromContext(ctx)
	id, err := s.repo.saveContact(ctx, user, id, c)
	return map[string]uuid.UUID{"id": id}, err
}

func (s *Service) deleteContact(ctx context.Context, c contactID) (any, error) {
	user, _ := auth.UserIDFromContext(ctx)
	return nil, s.repo.deleteContact(ctx, user, c.ID)
}
