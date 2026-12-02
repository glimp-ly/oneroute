//go:build neon_integration

package storage_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/config"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/storage"
)

func loadNeonDevConfig(t *testing.T) *config.Config {
	t.Helper()
	envPath := filepath.Join("..", "..", "..", ".env")
	cfg, err := config.Load(envPath)
	if err != nil {
		t.Fatalf("load Neon dev config (.env.dev.enc via SOPS or backend/.env): %v", err)
	}
	return cfg
}

func TestNeonDevPostgresConnectivity(t *testing.T) {
	cfg := loadNeonDevConfig(t)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	pool, err := db.NewPool(ctx, cfg.DB.DatabaseURL, cfg.App.Timezone)
	if err != nil {
		t.Fatalf("db.NewPool against Neon dev failed: %v", err)
	}
	defer pool.Close()

	if err := db.Ping(ctx, pool); err != nil {
		t.Fatalf("db.Ping failed: %v", err)
	}

	var one int
	var dbName string
	if err := pool.QueryRow(ctx, "SELECT 1, current_database()").Scan(&one, &dbName); err != nil {
		t.Fatalf("SELECT 1 failed: %v", err)
	}
	if one != 1 || dbName == "" {
		t.Fatalf("unexpected query result: one=%d db=%q", one, dbName)
	}
	t.Logf("Neon dev Postgres OK: SELECT 1 = %d, database = %s", one, dbName)
}

func TestNeonDevObjectStorageBothBuckets(t *testing.T) {
	cfg := loadNeonDevConfig(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	store, err := storage.NewS3Storage(ctx, storage.S3Config{
		Endpoint:            cfg.Storage.Endpoint,
		PublicURL:           cfg.Storage.PublicURL,
		Region:              cfg.Storage.Region,
		AccessKeyID:         cfg.Storage.AccessKey,
		SecretAccessKey:     cfg.Storage.SecretKey,
		PublicBucket:        cfg.Storage.BucketPublic,
		PrivateBucket:       cfg.Storage.BucketPrivate,
		UsePathStyle:        cfg.Storage.UsePathStyle,
		DefaultPresignedTTL: cfg.Storage.PresignedTTL,
	})
	if err != nil {
		t.Fatalf("NewS3Storage failed: %v", err)
	}

	if err := store.HealthCheck(ctx); err != nil {
		t.Fatalf("S3Storage.HealthCheck failed: %v", err)
	}

	httpClient := &http.Client{Timeout: 15 * time.Second}

	t.Run("public bucket presigned PUT, public GET, and DELETE", func(t *testing.T) {
		// Minimal valid 1x1 PNG bytes.
		payload := []byte{
			0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
			0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		}

		upload, err := store.GeneratePresignedUploadURL(ctx, storage.PresignedUploadRequest{
			Target:        storage.BucketTargetPublic,
			Prefix:        "smoke-test",
			ContentType:   "image/png",
			ContentLength: int64(len(payload)),
			TTL:           5 * time.Minute,
		})
		if err != nil {
			t.Fatalf("GeneratePresignedUploadURL(public): %v", err)
		}
		defer func() {
			if delErr := store.Delete(context.Background(), store.PublicBucket(), upload.ObjectKey); delErr != nil {
				t.Errorf("cleanup delete public object failed: %v", delErr)
			}
		}()

		putReq, err := http.NewRequestWithContext(ctx, upload.Method, upload.URL, bytes.NewReader(payload))
		if err != nil {
			t.Fatalf("build PUT request: %v", err)
		}
		for k, v := range upload.Headers {
			putReq.Header.Set(k, v)
		}
		putReq.ContentLength = int64(len(payload))

		putResp, err := httpClient.Do(putReq)
		if err != nil {
			t.Fatalf("presigned PUT public object: %v", err)
		}
		putBody, _ := io.ReadAll(putResp.Body)
		_ = putResp.Body.Close()
		if putResp.StatusCode < 200 || putResp.StatusCode >= 300 {
			t.Fatalf("presigned PUT public status = %d, body = %s", putResp.StatusCode, string(putBody))
		}

		publicURL, err := store.BuildPublicURL(upload.ObjectKey)
		if err != nil {
			t.Fatalf("BuildPublicURL: %v", err)
		}
		getReq, err := http.NewRequestWithContext(ctx, http.MethodGet, publicURL, nil)
		if err != nil {
			t.Fatalf("build GET request: %v", err)
		}
		getResp, err := httpClient.Do(getReq)
		if err != nil {
			t.Fatalf("public GET object: %v", err)
		}
		gotBytes, _ := io.ReadAll(getResp.Body)
		_ = getResp.Body.Close()
		if getResp.StatusCode != http.StatusOK {
			t.Fatalf("public GET status = %d, want 200", getResp.StatusCode)
		}
		if !bytes.Equal(gotBytes, payload) {
			t.Fatalf("public GET bytes mismatch: got %d bytes, want %d bytes", len(gotBytes), len(payload))
		}
		t.Logf("Neon public bucket (%s) OK: presigned PUT + public GET + DELETE verified (key=%s)", store.PublicBucket(), upload.ObjectKey)
	})

	t.Run("private bucket presigned PUT, presigned attachment GET, and DELETE", func(t *testing.T) {
		payload := []byte("%PDF-1.4\n%OneRoute smoke test\n%%EOF\n")

		upload, err := store.GeneratePresignedUploadURL(ctx, storage.PresignedUploadRequest{
			Target:        storage.BucketTargetPrivate,
			Prefix:        "smoke-test",
			ContentType:   "application/pdf",
			ContentLength: int64(len(payload)),
			TTL:           5 * time.Minute,
		})
		if err != nil {
			t.Fatalf("GeneratePresignedUploadURL(private): %v", err)
		}
		defer func() {
			if delErr := store.Delete(context.Background(), store.PrivateBucket(), upload.ObjectKey); delErr != nil {
				t.Errorf("cleanup delete private object failed: %v", delErr)
			}
		}()

		putReq, err := http.NewRequestWithContext(ctx, upload.Method, upload.URL, bytes.NewReader(payload))
		if err != nil {
			t.Fatalf("build PUT request: %v", err)
		}
		for k, v := range upload.Headers {
			putReq.Header.Set(k, v)
		}
		putReq.ContentLength = int64(len(payload))

		putResp, err := httpClient.Do(putReq)
		if err != nil {
			t.Fatalf("presigned PUT private object: %v", err)
		}
		putBody, _ := io.ReadAll(putResp.Body)
		_ = putResp.Body.Close()
		if putResp.StatusCode < 200 || putResp.StatusCode >= 300 {
			t.Fatalf("presigned PUT private status = %d, body = %s", putResp.StatusCode, string(putBody))
		}

		downloadURL, err := store.GeneratePresignedDownloadURL(ctx, upload.ObjectKey, "smoke.pdf", 2*time.Minute)
		if err != nil {
			t.Fatalf("GeneratePresignedDownloadURL: %v", err)
		}
		getReq, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
		if err != nil {
			t.Fatalf("build presigned GET request: %v", err)
		}
		getResp, err := httpClient.Do(getReq)
		if err != nil {
			t.Fatalf("presigned GET private object: %v", err)
		}
		gotBytes, _ := io.ReadAll(getResp.Body)
		_ = getResp.Body.Close()
		if getResp.StatusCode != http.StatusOK {
			t.Fatalf("presigned GET status = %d, want 200", getResp.StatusCode)
		}
		disp := getResp.Header.Get("Content-Disposition")
		if !strings.Contains(strings.ToLower(disp), "attachment") {
			t.Errorf("Content-Disposition = %q, want attachment", disp)
		}
		if !bytes.Equal(gotBytes, payload) {
			t.Fatalf("presigned GET bytes mismatch: got %d bytes, want %d bytes", len(gotBytes), len(payload))
		}
		t.Logf("Neon private bucket (%s) OK: presigned PUT + presigned attachment GET + DELETE verified (key=%s)", store.PrivateBucket(), upload.ObjectKey)
	})
}
