package authidentity

import (
	"context"
	"errors"
	"strings"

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

func (s *Service) patchProfile(ctx context.Context, p profilePatch) (any, error) {
	for _, v := range []*string{p.Nombres, p.Apellidos, p.Telefono} {
		if v != nil && strings.TrimSpace(*v) == "" {
			return nil, httpx.BadRequest("Campo de perfil vacio.")
		}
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
