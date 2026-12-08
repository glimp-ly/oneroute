package storage_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/glimp-ly/oneroute/backend/internal/shared/storage"
)

func newTestS3Storage(t *testing.T) *storage.S3Storage {
	t.Helper()
	store, err := storage.NewS3Storage(context.Background(), storage.S3Config{
		Endpoint:            "https://br-test.storage.us-east-1.aws.neon.tech",
		PublicURL:           "https://br-test.storage.us-east-1.aws.neon.tech",
		Region:              "us-east-1",
		AccessKeyID:         "test-access-key",
		SecretAccessKey:     "test-secret-key",
		PublicBucket:        "public-media",
		PrivateBucket:       "private-docs",
		UsePathStyle:        true,
		DefaultPresignedTTL: 3 * time.Minute,
	})
	if err != nil {
		t.Fatalf("NewS3Storage failed: %v", err)
	}
	return store
}

func TestNewS3Storage_ConfigValidation(t *testing.T) {
	cases := []struct {
		name    string
		cfg     storage.S3Config
		wantErr bool
	}{
		{
			name: "valid config",
			cfg: storage.S3Config{
				Endpoint:        "https://example.storage.neon.tech",
				AccessKeyID:     "ak",
				SecretAccessKey: "sk",
				PublicBucket:    "public-media",
				PrivateBucket:   "private-docs",
				UsePathStyle:    true,
			},
			wantErr: false,
		},
		{
			name: "missing endpoint",
			cfg: storage.S3Config{
				AccessKeyID:     "ak",
				SecretAccessKey: "sk",
				PublicBucket:    "public-media",
				PrivateBucket:   "private-docs",
			},
			wantErr: true,
		},
		{
			name: "missing secret",
			cfg: storage.S3Config{
				Endpoint:      "https://example.storage.neon.tech",
				AccessKeyID:   "ak",
				PublicBucket:  "public-media",
				PrivateBucket: "private-docs",
			},
			wantErr: true,
		},
		{
			name: "missing private bucket",
			cfg: storage.S3Config{
				Endpoint:        "https://example.storage.neon.tech",
				AccessKeyID:     "ak",
				SecretAccessKey: "sk",
				PublicBucket:    "public-media",
			},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := storage.NewS3Storage(context.Background(), tc.cfg)
			if tc.wantErr && err == nil {
				t.Fatalf("expected error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestS3Storage_GeneratePresignedUploadURL(t *testing.T) {
	store := newTestS3Storage(t)
	ctx := context.Background()

	t.Run("public media image generates UUID key and public URL", func(t *testing.T) {
		res, err := store.GeneratePresignedUploadURL(ctx, storage.PresignedUploadRequest{
			Target:        storage.BucketTargetPublic,
			Prefix:        "profiles",
			ContentType:   "image/png",
			ContentLength: 2048,
			TTL:           5 * time.Minute,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Method != "PUT" {
			t.Errorf("Method = %q, want PUT", res.Method)
		}
		if res.Bucket != "public-media" {
			t.Errorf("Bucket = %q, want public-media", res.Bucket)
		}
		if !strings.HasPrefix(res.ObjectKey, "profiles/") || !strings.HasSuffix(res.ObjectKey, ".png") {
			t.Errorf("ObjectKey = %q, want profiles/<uuid>.png", res.ObjectKey)
		}
		uuidPart := strings.TrimSuffix(strings.TrimPrefix(res.ObjectKey, "profiles/"), ".png")
		if _, err := uuid.Parse(uuidPart); err != nil {
			t.Errorf("ObjectKey does not contain valid UUID (%q): %v", uuidPart, err)
		}
		if res.PublicURL != "https://br-test.storage.us-east-1.aws.neon.tech/public-media/"+res.ObjectKey {
			t.Errorf("PublicURL = %q", res.PublicURL)
		}
		parsed, err := url.Parse(res.URL)
		if err != nil {
			t.Fatalf("invalid presigned URL: %v", err)
		}
		if !strings.Contains(parsed.Path, "/public-media/"+res.ObjectKey) {
			t.Errorf("expected path-style bucket/key in URL path, got %q", parsed.Path)
		}
		if parsed.Query().Get("X-Amz-Signature") == "" {
			t.Errorf("expected SigV4 signature query param in URL")
		}
		const wantCacheControl = "public, max-age=31536000, immutable"
		if got := res.Headers["Cache-Control"]; got != wantCacheControl {
			t.Errorf("Headers[Cache-Control] = %q, want %q", got, wantCacheControl)
		}
		if signedHeaders := parsed.Query().Get("X-Amz-SignedHeaders"); !strings.Contains(signedHeaders, "cache-control") {
			t.Errorf("X-Amz-SignedHeaders = %q, want cache-control included", signedHeaders)
		}
	})

	t.Run("private docs PDF omits PublicURL", func(t *testing.T) {
		res, err := store.GeneratePresignedUploadURL(ctx, storage.PresignedUploadRequest{
			Target:        storage.BucketTargetPrivate,
			Prefix:        "dni",
			ContentType:   "application/pdf",
			ContentLength: 4096,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Bucket != "private-docs" {
			t.Errorf("Bucket = %q, want private-docs", res.Bucket)
		}
		if res.PublicURL != "" {
			t.Errorf("PublicURL should be empty for private bucket, got %q", res.PublicURL)
		}
		if !strings.HasSuffix(res.ObjectKey, ".pdf") {
			t.Errorf("ObjectKey = %q, want .pdf suffix", res.ObjectKey)
		}
		if got, exists := res.Headers["Cache-Control"]; exists {
			t.Errorf("Headers[Cache-Control] should be absent for private upload, got %q", got)
		}
		parsed, err := url.Parse(res.URL)
		if err != nil {
			t.Fatalf("invalid presigned URL: %v", err)
		}
		if signedHeaders := parsed.Query().Get("X-Amz-SignedHeaders"); strings.Contains(signedHeaders, "cache-control") {
			t.Errorf("X-Amz-SignedHeaders = %q, must not include cache-control for private upload", signedHeaders)
		}
	})

	t.Run("rejects PDF on public media bucket", func(t *testing.T) {
		_, err := store.GeneratePresignedUploadURL(ctx, storage.PresignedUploadRequest{
			Target:        storage.BucketTargetPublic,
			ContentType:   "application/pdf",
			ContentLength: 1024,
		})
		if !errors.Is(err, storage.ErrUnsupportedContentType) {
			t.Fatalf("err = %v, want ErrUnsupportedContentType", err)
		}
	})

	t.Run("rejects HTML on private bucket", func(t *testing.T) {
		_, err := store.GeneratePresignedUploadURL(ctx, storage.PresignedUploadRequest{
			Target:        storage.BucketTargetPrivate,
			ContentType:   "text/html",
			ContentLength: 1024,
		})
		if !errors.Is(err, storage.ErrUnsupportedContentType) {
			t.Fatalf("err = %v, want ErrUnsupportedContentType", err)
		}
	})

	t.Run("rejects oversized upload and non-positive size", func(t *testing.T) {
		_, err := store.GeneratePresignedUploadURL(ctx, storage.PresignedUploadRequest{
			Target:        storage.BucketTargetPublic,
			ContentType:   "image/jpeg",
			ContentLength: storage.MaxPublicUploadBytes + 1,
		})
		if !errors.Is(err, storage.ErrFileTooLarge) {
			t.Fatalf("err = %v, want ErrFileTooLarge", err)
		}

		_, err = store.GeneratePresignedUploadURL(ctx, storage.PresignedUploadRequest{
			Target:        storage.BucketTargetPublic,
			ContentType:   "image/jpeg",
			ContentLength: 0,
		})
		if !errors.Is(err, storage.ErrInvalidContentLength) {
			t.Fatalf("err = %v, want ErrInvalidContentLength", err)
		}
	})

	t.Run("rejects path traversal prefix", func(t *testing.T) {
		_, err := store.GeneratePresignedUploadURL(ctx, storage.PresignedUploadRequest{
			Target:        storage.BucketTargetPrivate,
			Prefix:        "../secrets",
			ContentType:   "application/pdf",
			ContentLength: 1024,
		})
		if !errors.Is(err, storage.ErrInvalidKey) {
			t.Fatalf("err = %v, want ErrInvalidKey", err)
		}
	})
}

func TestS3Storage_GeneratePresignedDownloadURL(t *testing.T) {
	store := newTestS3Storage(t)
	ctx := context.Background()

	t.Run("forces attachment disposition on private bucket within 1-5m TTL", func(t *testing.T) {
		signedURL, err := store.GeneratePresignedDownloadURL(ctx, "dni/doc-123.pdf", "mi_dni.pdf", 2*time.Minute)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		parsed, err := url.Parse(signedURL)
		if err != nil {
			t.Fatalf("parse URL: %v", err)
		}
		if !strings.Contains(parsed.Path, "/private-docs/dni/doc-123.pdf") {
			t.Errorf("expected private-docs path-style URL, got %q", parsed.Path)
		}
		disp := parsed.Query().Get("response-content-disposition")
		if disp != `attachment; filename="mi_dni.pdf"` {
			t.Errorf("response-content-disposition = %q, want attachment; filename=\"mi_dni.pdf\"", disp)
		}
	})

	t.Run("rejects TTL outside 1-5 minute bounds", func(t *testing.T) {
		if _, err := store.GeneratePresignedDownloadURL(ctx, "dni/doc.pdf", "", 30*time.Second); !errors.Is(err, storage.ErrInvalidTTL) {
			t.Fatalf("err = %v, want ErrInvalidTTL for <1m", err)
		}
		if _, err := store.GeneratePresignedDownloadURL(ctx, "dni/doc.pdf", "", 10*time.Minute); !errors.Is(err, storage.ErrInvalidTTL) {
			t.Fatalf("err = %v, want ErrInvalidTTL for >5m", err)
		}
	})
}

func TestS3Storage_GeneratePresignedInlineURL(t *testing.T) {
	store := newTestS3Storage(t)
	ctx := context.Background()

	var inlineStore storage.InlinePresignedStorage = store
	if inlineStore == nil {
		t.Fatal("expected S3Storage to implement InlinePresignedStorage")
	}

	t.Run("forces inline disposition on private bucket within 1-5m TTL", func(t *testing.T) {
		signedURL, err := store.GeneratePresignedInlineURL(ctx, "dni/doc-123.pdf", "../unsafe\\mi_dni.pdf", 2*time.Minute)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		parsed, err := url.Parse(signedURL)
		if err != nil {
			t.Fatalf("parse URL: %v", err)
		}
		if !strings.Contains(parsed.Path, "/private-docs/dni/doc-123.pdf") {
			t.Errorf("expected private-docs path-style URL, got %q", parsed.Path)
		}
		disp := parsed.Query().Get("response-content-disposition")
		if disp != `inline; filename="mi_dni.pdf"` {
			t.Errorf("response-content-disposition = %q, want inline; filename=\"mi_dni.pdf\"", disp)
		}
	})

	t.Run("falls back to bare inline when filename is empty or unsafe", func(t *testing.T) {
		signedURL, err := store.GeneratePresignedInlineURL(ctx, "dni/doc-123.pdf", "///", 0)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		parsed, err := url.Parse(signedURL)
		if err != nil {
			t.Fatalf("parse URL: %v", err)
		}
		disp := parsed.Query().Get("response-content-disposition")
		if disp != "inline" {
			t.Errorf("response-content-disposition = %q, want inline", disp)
		}
	})

	t.Run("rejects TTL outside 1-5 minute bounds", func(t *testing.T) {
		if _, err := store.GeneratePresignedInlineURL(ctx, "dni/doc.pdf", "doc.pdf", 30*time.Second); !errors.Is(err, storage.ErrInvalidTTL) {
			t.Fatalf("err = %v, want ErrInvalidTTL for <1m", err)
		}
		if _, err := store.GeneratePresignedInlineURL(ctx, "dni/doc.pdf", "doc.pdf", 10*time.Minute); !errors.Is(err, storage.ErrInvalidTTL) {
			t.Fatalf("err = %v, want ErrInvalidTTL for >5m", err)
		}
	})
}

func TestS3Storage_BuildPublicURL(t *testing.T) {
	t.Run("path-style endpoint when PublicURL equals Endpoint includes bucket", func(t *testing.T) {
		store := newTestS3Storage(t)

		got, err := store.BuildPublicURL("/profiles/avatar.webp")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := "https://br-test.storage.us-east-1.aws.neon.tech/public-media/profiles/avatar.webp"
		if got != want {
			t.Errorf("BuildPublicURL = %q, want %q", got, want)
		}

		if _, err := store.BuildPublicURL("../escape.png"); !errors.Is(err, storage.ErrInvalidKey) {
			t.Fatalf("err = %v, want ErrInvalidKey", err)
		}
	})

	t.Run("path-style endpoint when PublicURL is empty falls back to Endpoint with bucket", func(t *testing.T) {
		store, err := storage.NewS3Storage(context.Background(), storage.S3Config{
			Endpoint:        "https://br-test.storage.us-east-1.aws.neon.tech",
			PublicURL:       "",
			Region:          "us-east-1",
			AccessKeyID:     "test-access-key",
			SecretAccessKey: "test-secret-key",
			PublicBucket:    "public-media",
			PrivateBucket:   "private-docs",
			UsePathStyle:    true,
		})
		if err != nil {
			t.Fatalf("NewS3Storage failed: %v", err)
		}

		got, err := store.BuildPublicURL("profiles/avatar.webp")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := "https://br-test.storage.us-east-1.aws.neon.tech/public-media/profiles/avatar.webp"
		if got != want {
			t.Errorf("BuildPublicURL = %q, want %q", got, want)
		}
	})

	t.Run("Cloudflare R2 bucket-scoped PublicURL omits bucket in BuildPublicURL and presigned upload", func(t *testing.T) {
		store, err := storage.NewS3Storage(context.Background(), storage.S3Config{
			Endpoint:        "https://account123.r2.cloudflarestorage.com",
			PublicURL:       "https://pub-123.r2.dev",
			Region:          "auto",
			AccessKeyID:     "r2-access-key",
			SecretAccessKey: "r2-secret-key",
			PublicBucket:    "public-media",
			PrivateBucket:   "private-docs",
			UsePathStyle:    true,
		})
		if err != nil {
			t.Fatalf("NewS3Storage failed: %v", err)
		}

		got, err := store.BuildPublicURL("/profiles/avatar.webp")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := "https://pub-123.r2.dev/profiles/avatar.webp"
		if got != want {
			t.Errorf("BuildPublicURL = %q, want %q", got, want)
		}

		res, err := store.GeneratePresignedUploadURL(context.Background(), storage.PresignedUploadRequest{
			Target:        storage.BucketTargetPublic,
			Prefix:        "profiles",
			ContentType:   "image/webp",
			ContentLength: 2048,
			TTL:           5 * time.Minute,
		})
		if err != nil {
			t.Fatalf("GeneratePresignedUploadURL failed: %v", err)
		}
		wantPub := "https://pub-123.r2.dev/" + res.ObjectKey
		if res.PublicURL != wantPub {
			t.Errorf("PublicURL = %q, want %q", res.PublicURL, wantPub)
		}
		parsed, err := url.Parse(res.URL)
		if err != nil {
			t.Fatalf("invalid presigned URL: %v", err)
		}
		if parsed.Host != "account123.r2.cloudflarestorage.com" {
			t.Errorf("presigned host = %q, want account123.r2.cloudflarestorage.com", parsed.Host)
		}
		if !strings.Contains(parsed.Path, "/public-media/"+res.ObjectKey) {
			t.Errorf("expected path-style bucket/key in presigned PUT path, got %q", parsed.Path)
		}
	})

	t.Run("custom PublicURL already ending with bucket does not duplicate bucket", func(t *testing.T) {
		store, err := storage.NewS3Storage(context.Background(), storage.S3Config{
			Endpoint:        "https://account123.r2.cloudflarestorage.com",
			PublicURL:       "https://cdn.oneroute.pe/public-media/",
			Region:          "auto",
			AccessKeyID:     "r2-access-key",
			SecretAccessKey: "r2-secret-key",
			PublicBucket:    "public-media",
			PrivateBucket:   "private-docs",
			UsePathStyle:    true,
		})
		if err != nil {
			t.Fatalf("NewS3Storage failed: %v", err)
		}

		got, err := store.BuildPublicURL("profiles/avatar.webp")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := "https://cdn.oneroute.pe/public-media/profiles/avatar.webp"
		if got != want {
			t.Errorf("BuildPublicURL = %q, want %q", got, want)
		}
	})
}

func TestS3Storage_UploadCacheControl(t *testing.T) {
	type capturedRequest struct {
		path         string
		cacheControl string
		contentType  string
	}
	var (
		mu       sync.Mutex
		requests []capturedRequest
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, capturedRequest{
			path:         r.URL.Path,
			cacheControl: r.Header.Get("Cache-Control"),
			contentType:  r.Header.Get("Content-Type"),
		})
		mu.Unlock()
		w.Header().Set("ETag", `"test-etag"`)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	store, err := storage.NewS3Storage(context.Background(), storage.S3Config{
		Endpoint:        srv.URL,
		PublicURL:       "https://pub-123.r2.dev",
		Region:          "auto",
		AccessKeyID:     "r2-access-key",
		SecretAccessKey: "r2-secret-key",
		PublicBucket:    "public-media",
		PrivateBucket:   "private-docs",
		UsePathStyle:    true,
	})
	if err != nil {
		t.Fatalf("NewS3Storage failed: %v", err)
	}

	ctx := context.Background()
	pubPayload := "fake-webp-bytes"
	pubURL, err := store.UploadPublic(ctx, "profiles/avatar.webp", strings.NewReader(pubPayload), int64(len(pubPayload)), "image/webp")
	if err != nil {
		t.Fatalf("UploadPublic failed: %v", err)
	}
	if pubURL != "https://pub-123.r2.dev/profiles/avatar.webp" {
		t.Errorf("UploadPublic URL = %q", pubURL)
	}

	privPayload := "fake-pdf-bytes"
	privKey, err := store.UploadPrivate(ctx, "dni/doc.pdf", strings.NewReader(privPayload), int64(len(privPayload)), "application/pdf")
	if err != nil {
		t.Fatalf("UploadPrivate failed: %v", err)
	}
	if privKey != "dni/doc.pdf" {
		t.Errorf("UploadPrivate key = %q, want dni/doc.pdf", privKey)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 2 {
		t.Fatalf("captured %d requests, want 2", len(requests))
	}

	if requests[0].path != "/public-media/profiles/avatar.webp" {
		t.Errorf("public request path = %q", requests[0].path)
	}
	if requests[0].cacheControl != "public, max-age=31536000, immutable" {
		t.Errorf("public Cache-Control = %q, want public, max-age=31536000, immutable", requests[0].cacheControl)
	}
	if requests[0].contentType != "image/webp" {
		t.Errorf("public Content-Type = %q, want image/webp", requests[0].contentType)
	}

	if requests[1].path != "/private-docs/dni/doc.pdf" {
		t.Errorf("private request path = %q", requests[1].path)
	}
	if requests[1].cacheControl != "private, no-store" {
		t.Errorf("private Cache-Control = %q, want private, no-store", requests[1].cacheControl)
	}
	if requests[1].contentType != "application/pdf" {
		t.Errorf("private Content-Type = %q, want application/pdf", requests[1].contentType)
	}
}
