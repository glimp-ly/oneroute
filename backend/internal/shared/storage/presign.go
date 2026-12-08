package storage

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
)

// BucketTarget selects whether an upload targets the public media or private documents bucket.
type BucketTarget string

const (
	BucketTargetPublic  BucketTarget = "public"
	BucketTargetPrivate BucketTarget = "private"
)

const (
	// Upload presign bounds and default.
	DefaultUploadTTL time.Duration = 5 * time.Minute
	MinUploadTTL     time.Duration = 1 * time.Minute
	MaxUploadTTL     time.Duration = 15 * time.Minute

	// Download presign bounds and default for private documents.
	DefaultDownloadTTL time.Duration = 3 * time.Minute
	MinDownloadTTL     time.Duration = 1 * time.Minute
	MaxDownloadTTL     time.Duration = 5 * time.Minute

	// Maximum accepted upload sizes per bucket target.
	MaxPublicUploadBytes  int64 = 5 << 20  // 5 MiB
	MaxPrivateUploadBytes int64 = 10 << 20 // 10 MiB
)

var (
	// ErrInvalidTarget indicates an unsupported bucket target.
	ErrInvalidTarget = errors.New("storage: bucket target must be public or private")
	// ErrUnsupportedContentType indicates a disallowed MIME type for the target bucket.
	ErrUnsupportedContentType = errors.New("storage: unsupported content type")
	// ErrInvalidContentLength indicates a non-positive content length.
	ErrInvalidContentLength = errors.New("storage: content length must be positive")
	// ErrFileTooLarge indicates the requested upload exceeds the bucket size limit.
	ErrFileTooLarge = errors.New("storage: content length exceeds maximum allowed size")
	// ErrInvalidTTL indicates a presign TTL outside allowed security bounds.
	ErrInvalidTTL = errors.New("storage: presign TTL out of allowed range")
)

var publicAllowedMIME = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
}

var privateAllowedMIME = map[string]string{
	"image/jpeg":      ".jpg",
	"image/png":       ".png",
	"image/webp":      ".webp",
	"application/pdf": ".pdf",
}

// PresignedUploadRequest describes a client direct-upload presign request.
// Raw client filenames are intentionally excluded; keys are always server-generated UUIDs.
type PresignedUploadRequest struct {
	Target        BucketTarget
	Prefix        string
	ContentType   string
	ContentLength int64
	TTL           time.Duration
}

// PresignedUploadResult returns the signed PUT URL and server-assigned object key.
type PresignedUploadResult struct {
	URL       string            `json:"url"`
	Method    string            `json:"method"`
	Bucket    string            `json:"bucket"`
	ObjectKey string            `json:"object_key"`
	PublicURL string            `json:"public_url,omitempty"`
	ExpiresAt time.Time         `json:"expires_at"`
	Headers   map[string]string `json:"headers"`
}

// PresignedStorage extends StorageProvider with presigned PUT/GET helpers and public URL building.
type PresignedStorage interface {
	StorageProvider
	GeneratePresignedUploadURL(ctx context.Context, req PresignedUploadRequest) (*PresignedUploadResult, error)
	GeneratePresignedDownloadURL(ctx context.Context, key, downloadFilename string, ttl time.Duration) (string, error)
	BuildPublicURL(key string) (string, error)
}

// InlinePresignedStorage is an optional capability for generating private GET URLs
// with Content-Disposition: inline for in-app document and image viewers.
type InlinePresignedStorage interface {
	GeneratePresignedInlineURL(ctx context.Context, key, filename string, ttl time.Duration) (string, error)
}

func validateUploadRequest(req PresignedUploadRequest) (normalizedMIME string, ext string, ttl time.Duration, err error) {
	var allowed map[string]string
	var maxBytes int64

	switch req.Target {
	case BucketTargetPublic:
		allowed = publicAllowedMIME
		maxBytes = MaxPublicUploadBytes
	case BucketTargetPrivate:
		allowed = privateAllowedMIME
		maxBytes = MaxPrivateUploadBytes
	default:
		return "", "", 0, ErrInvalidTarget
	}

	mimeType := strings.ToLower(strings.TrimSpace(strings.Split(req.ContentType, ";")[0]))
	ext, ok := allowed[mimeType]
	if !ok {
		return "", "", 0, fmt.Errorf("%w: %q", ErrUnsupportedContentType, req.ContentType)
	}

	if req.ContentLength <= 0 {
		return "", "", 0, ErrInvalidContentLength
	}
	if req.ContentLength > maxBytes {
		return "", "", 0, fmt.Errorf("%w: max %d bytes", ErrFileTooLarge, maxBytes)
	}

	effectiveTTL := req.TTL
	if effectiveTTL == 0 {
		effectiveTTL = DefaultUploadTTL
	}
	if effectiveTTL < MinUploadTTL || effectiveTTL > MaxUploadTTL {
		return "", "", 0, fmt.Errorf("%w: upload TTL must be between %s and %s", ErrInvalidTTL, MinUploadTTL, MaxUploadTTL)
	}

	return mimeType, ext, effectiveTTL, nil
}

func validateDownloadTTL(ttl time.Duration) (time.Duration, error) {
	if ttl == 0 {
		return DefaultDownloadTTL, nil
	}
	if ttl < MinDownloadTTL || ttl > MaxDownloadTTL {
		return 0, fmt.Errorf("%w: download TTL must be between %s and %s", ErrInvalidTTL, MinDownloadTTL, MaxDownloadTTL)
	}
	return ttl, nil
}

// generateSafeObjectKey generates a fresh UUID object key with an optional sanitized folder prefix.
func generateSafeObjectKey(prefix, ext string) (string, error) {
	id := uuid.NewString() + ext
	trimmed := strings.TrimSpace(prefix)
	if trimmed == "" {
		return id, nil
	}
	cleanPrefix, err := sanitizeKey(strings.TrimSuffix(trimmed, "/"))
	if err != nil {
		return "", err
	}
	return path.Join(cleanPrefix, id), nil
}

func formatContentDisposition(dispositionType, filename string) string {
	clean := strings.TrimSpace(filename)
	if clean == "" {
		return dispositionType
	}
	// Strip path components and unsafe header characters.
	clean = path.Base(strings.ReplaceAll(clean, "\\", "/"))
	var b strings.Builder
	for _, r := range clean {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	safe := strings.Trim(b.String(), ".")
	if safe == "" {
		return dispositionType
	}
	return fmt.Sprintf(`%s; filename="%s"`, dispositionType, safe)
}

func formatAttachmentDisposition(filename string) string {
	return formatContentDisposition("attachment", filename)
}

func formatInlineDisposition(filename string) string {
	return formatContentDisposition("inline", filename)
}
