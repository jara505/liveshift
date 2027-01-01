package config

import (
	"os"
	"testing"
)

func TestConfigLoad(t *testing.T) {
	// Set env vars for deterministic test
	os.Setenv("PORT", "9090")
	os.Setenv("DB_HOST", "localhost")
	os.Setenv("DB_PORT", "5432")
	os.Setenv("DB_USER", "test")
	os.Setenv("DB_PASSWORD", "test")
	os.Setenv("DB_NAME", "testdb")

	cfg := LoadConfig()

	if cfg.Port != "9090" {
		t.Errorf("expected Port 9090, got %s", cfg.Port)
	}
	if cfg.DBHost != "localhost" {
		t.Errorf("expected DBHost localhost, got %s", cfg.DBHost)
	}
	if cfg.DBPort != "5432" {
		t.Errorf("expected DBPort 5432, got %s", cfg.DBPort)
	}
	if cfg.DBUser != "test" {
		t.Errorf("expected DBUser test, got %s", cfg.DBUser)
	}
	if cfg.DBPassword != "test" {
		t.Errorf("expected DBPassword test, got %s", cfg.DBPassword)
	}
	if cfg.DBName != "testdb" {
		t.Errorf("expected DBName testdb, got %s", cfg.DBName)
	}
}

func TestConfigDatabaseURL(t *testing.T) {
	// Clear any DATABASE_URL inherited from the runner so the URL is built
	// from the individual DB_* variables.
	t.Setenv("DATABASE_URL", "")
	t.Setenv("DB_HOST", "postgres")
	t.Setenv("DB_PORT", "5432")
	t.Setenv("DB_USER", "user")
	t.Setenv("DB_PASSWORD", "pass")
	t.Setenv("DB_NAME", "db")

	cfg := LoadConfig()

	expected := "postgres://user:pass@postgres:5432/db?sslmode=disable"
	if cfg.DatabaseURL() != expected {
		t.Errorf("expected DatabaseURL %s, got %s", expected, cfg.DatabaseURL())
	}
}

func TestConfigDatabaseURLFromEnv(t *testing.T) {
	dsn := "postgres://override:secret@db:5432/custom?sslmode=disable"
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("DB_HOST", "postgres")
	t.Setenv("DB_PORT", "5432")
	t.Setenv("DB_USER", "user")
	t.Setenv("DB_PASSWORD", "pass")
	t.Setenv("DB_NAME", "db")

	cfg := LoadConfig()

	if cfg.DatabaseURL() != dsn {
		t.Errorf("expected DatabaseURL %s, got %s", dsn, cfg.DatabaseURL())
	}
}

func TestConfigServerAddress(t *testing.T) {
	os.Setenv("PORT", "8080")

	cfg := LoadConfig()

	if cfg.ServerAddress() != ":8080" {
		t.Errorf("expected ServerAddress :8080, got %s", cfg.ServerAddress())
	}
}