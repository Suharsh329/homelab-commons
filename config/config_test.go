package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Suharsh329/homelab-commons/config"
)

type AppConfig struct {
	Host     string `env:"HOST" default:"localhost"`
	Port     int    `env:"PORT" default:"8080"`
	Debug    bool   `env:"DEBUG" default:"false"`
	DBPath   string `env:"DB_PATH" required:"true"`
	LogLevel string `env:"LOG_LEVEL"`
}

type ConfigWithFloat struct {
	Rate float64 `env:"RATE" default:"1.5"`
}

func TestLoad_FromEnvVars(t *testing.T) {
	t.Setenv("HOST", "0.0.0.0")
	t.Setenv("PORT", "3000")
	t.Setenv("DEBUG", "true")
	t.Setenv("DB_PATH", "/data/app.db")
	t.Setenv("LOG_LEVEL", "info")

	var cfg AppConfig
	if err := config.Load(&cfg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Host != "0.0.0.0" {
		t.Errorf("Host = %q, want %q", cfg.Host, "0.0.0.0")
	}
	if cfg.Port != 3000 {
		t.Errorf("Port = %d, want %d", cfg.Port, 3000)
	}
	if cfg.Debug != true {
		t.Errorf("Debug = %v, want %v", cfg.Debug, true)
	}
	if cfg.DBPath != "/data/app.db" {
		t.Errorf("DBPath = %q, want %q", cfg.DBPath, "/data/app.db")
	}
	if cfg.LogLevel != "info" {
		t.Errorf("LogLevel = %q, want %q", cfg.LogLevel, "info")
	}
}

func TestLoad_Defaults(t *testing.T) {
	t.Setenv("DB_PATH", "/data/app.db")

	var cfg AppConfig
	if err := config.Load(&cfg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Host != "localhost" {
		t.Errorf("Host = %q, want %q", cfg.Host, "localhost")
	}
	if cfg.Port != 8080 {
		t.Errorf("Port = %d, want %d", cfg.Port, 8080)
	}
	if cfg.Debug != false {
		t.Errorf("Debug = %v, want %v", cfg.Debug, false)
	}
}

func TestLoad_RequiredFieldMissing(t *testing.T) {
	// DB_PATH is required but not set
	var cfg AppConfig
	err := config.Load(&cfg)
	if err == nil {
		t.Fatal("expected error for missing required field, got nil")
	}
}

func TestLoad_InvalidInt(t *testing.T) {
	t.Setenv("PORT", "notanumber")
	t.Setenv("DB_PATH", "/data/app.db")

	var cfg AppConfig
	err := config.Load(&cfg)
	if err == nil {
		t.Fatal("expected error for invalid int, got nil")
	}
}

func TestLoad_FloatField(t *testing.T) {
	t.Setenv("RATE", "3.14")

	var cfg ConfigWithFloat
	if err := config.Load(&cfg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Rate != 3.14 {
		t.Errorf("Rate = %f, want %f", cfg.Rate, 3.14)
	}
}

func TestLoad_FloatDefault(t *testing.T) {
	var cfg ConfigWithFloat
	if err := config.Load(&cfg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Rate != 1.5 {
		t.Errorf("Rate = %f, want %f", cfg.Rate, 1.5)
	}
}

func TestLoad_NonPointerErrors(t *testing.T) {
	var cfg AppConfig
	err := config.Load(cfg)
	if err == nil {
		t.Fatal("expected error for non-pointer arg, got nil")
	}
}

func TestLoad_FromEnvFile(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, ".env")
	if err := os.WriteFile(envFile, []byte("DB_PATH=/from/file\nHOST=filehost\n"), 0644); err != nil {
		t.Fatal(err)
	}

	var cfg AppConfig
	if err := config.Load(&cfg, config.WithEnvFile(envFile)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.DBPath != "/from/file" {
		t.Errorf("DBPath = %q, want %q", cfg.DBPath, "/from/file")
	}
	if cfg.Host != "filehost" {
		t.Errorf("Host = %q, want %q", cfg.Host, "filehost")
	}
}

func TestLoad_EnvVarOverridesFile(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, ".env")
	if err := os.WriteFile(envFile, []byte("DB_PATH=/from/file\n"), 0644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("DB_PATH", "/from/env")

	var cfg AppConfig
	if err := config.Load(&cfg, config.WithEnvFile(envFile)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.DBPath != "/from/env" {
		t.Errorf("DBPath = %q, want %q (env var should override file)", cfg.DBPath, "/from/env")
	}
}

func TestLoad_MissingEnvFileIgnored(t *testing.T) {
	t.Setenv("DB_PATH", "/data/app.db")

	var cfg AppConfig
	err := config.Load(&cfg, config.WithEnvFile("/nonexistent/.env"))
	if err != nil {
		t.Fatalf("missing env file should be ignored, got error: %v", err)
	}
}

func TestLoad_Prefix(t *testing.T) {
	t.Setenv("MYAPP_HOST", "prefixed-host")
	t.Setenv("MYAPP_DB_PATH", "/prefixed/path")

	var cfg AppConfig
	if err := config.Load(&cfg, config.WithPrefix("MYAPP_")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Host != "prefixed-host" {
		t.Errorf("Host = %q, want %q", cfg.Host, "prefixed-host")
	}
	if cfg.DBPath != "/prefixed/path" {
		t.Errorf("DBPath = %q, want %q", cfg.DBPath, "/prefixed/path")
	}
}
