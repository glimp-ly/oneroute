package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveDirectDatabaseURL(t *testing.T) {
	clearDBEnv := func(t *testing.T) {
		t.Helper()
		for _, k := range []string{"DATABASE_URL_DIRECT", "DATABASE_URL_UNPOOLED"} {
			t.Setenv(k, "")
			_ = os.Unsetenv(k)
		}
	}

	t.Run("missing direct url returns non-secret error", func(t *testing.T) {
		clearDBEnv(t)
		if _, err := resolveDirectDatabaseURL(); err == nil {
			t.Fatal("expected error when direct url is missing")
		}
	})

	t.Run("rejects pooler url and never leaks credentials", func(t *testing.T) {
		clearDBEnv(t)
		const secretPass = "super_secret_pg_password_123"
		t.Setenv("DATABASE_URL_DIRECT", "postgresql://neondb_owner:"+secretPass+"@ep-bold-sun-pooler.us-east-1.aws.neon.tech/neondb?sslmode=require")
		_, err := resolveDirectDatabaseURL()
		if err == nil {
			t.Fatal("expected error for pooler hostname")
		}
		if strings.Contains(err.Error(), secretPass) {
			t.Fatalf("error leaked secret password: %v", err)
		}
	})

	t.Run("rejects invalid scheme without leaking credentials", func(t *testing.T) {
		clearDBEnv(t)
		const secretPass = "secret_scheme_pass_999"
		t.Setenv("DATABASE_URL_DIRECT", "mysql://user:"+secretPass+"@localhost:3306/db")
		_, err := resolveDirectDatabaseURL()
		if err == nil {
			t.Fatal("expected error for non-postgres scheme")
		}
		if strings.Contains(err.Error(), secretPass) {
			t.Fatalf("error leaked secret password: %v", err)
		}
	})

	t.Run("accepts DATABASE_URL_DIRECT and DATABASE_URL_UNPOOLED fallback", func(t *testing.T) {
		clearDBEnv(t)
		want := "postgresql://user:pass@ep-bold-sun.us-east-1.aws.neon.tech/neondb?sslmode=require"
		t.Setenv("DATABASE_URL_DIRECT", want)
		got, err := resolveDirectDatabaseURL()
		if err != nil {
			t.Fatalf("unexpected error for DATABASE_URL_DIRECT: %v", err)
		}
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}

		clearDBEnv(t)
		t.Setenv("DATABASE_URL_UNPOOLED", want)
		got, err = resolveDirectDatabaseURL()
		if err != nil {
			t.Fatalf("unexpected error for DATABASE_URL_UNPOOLED: %v", err)
		}
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}

func TestRunMigrationsValidation(t *testing.T) {
	if err := runMigrations(context.Background(), t.TempDir(), "down"); err == nil {
		t.Fatal("expected error for unsupported action")
	}

	missingDir := filepath.Join(t.TempDir(), "does-not-exist")
	if err := runMigrations(context.Background(), missingDir, "up"); err == nil {
		t.Fatal("expected error for missing migrations directory")
	}
}
