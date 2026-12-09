package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/joho/godotenv"
	"github.com/pressly/goose/v3"
)

func resolveDirectDatabaseURL() (string, error) {
	directURL := strings.TrimSpace(os.Getenv("DATABASE_URL_DIRECT"))
	if directURL == "" {
		directURL = strings.TrimSpace(os.Getenv("DATABASE_URL_UNPOOLED"))
	}
	if directURL == "" {
		return "", errors.New("DATABASE_URL_DIRECT must be configured to run migrations")
	}

	parsed, err := url.Parse(directURL)
	if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") || parsed.Host == "" {
		return "", errors.New("DATABASE_URL_DIRECT must be a valid postgres:// or postgresql:// URL")
	}
	if strings.Contains(strings.ToLower(parsed.Hostname()), "-pooler") {
		return "", errors.New("DATABASE_URL_DIRECT must target a direct non-pooler host")
	}

	return directURL, nil
}

func runMigrations(ctx context.Context, migrationsDir, action string) error {
	if err := godotenv.Load(".env"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("migrations: load .env: %w", err)
	}

	cleanAction := strings.ToLower(strings.TrimSpace(action))
	if cleanAction != "up" && cleanAction != "status" {
		return fmt.Errorf("migrations: unsupported action %q", action)
	}

	cleanDir := strings.TrimSpace(migrationsDir)
	if cleanDir == "" {
		cleanDir = "migrations"
	}
	info, err := os.Stat(cleanDir)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("migrations: directory %q not found", cleanDir)
	}

	directURL, err := resolveDirectDatabaseURL()
	if err != nil {
		return err
	}

	conn, err := sql.Open("pgx", directURL)
	if err != nil {
		return errors.New("migrations: failed to initialize postgres driver")
	}
	defer func() {
		_ = conn.Close()
	}()

	if err := conn.PingContext(ctx); err != nil {
		return fmt.Errorf("migrations: database ping failed (check DATABASE_URL_DIRECT connectivity): %T", err)
	}

	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("migrations: set postgres dialect: %w", err)
	}

	switch cleanAction {
	case "up":
		if err := goose.UpContext(ctx, conn, cleanDir); err != nil {
			return fmt.Errorf("migrations: goose up failed: %w", err)
		}
	case "status":
		if err := goose.StatusContext(ctx, conn, cleanDir); err != nil {
			return fmt.Errorf("migrations: goose status failed: %w", err)
		}
	}
	return nil
}
