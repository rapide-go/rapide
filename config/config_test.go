package config_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/rapide-go/rapide/config"
)

type testAppConfig struct {
	Name  string        `env:"APP_NAME" default:"Rapide"`
	Port  int           `env:"APP_PORT" default:"8080"`
	Debug bool          `env:"APP_DEBUG" default:"false"`
	TTL   time.Duration `env:"CACHE_TTL" default:"5m"`
	Hosts []string      `env:"ALLOWED_HOSTS" default:"localhost,127.0.0.1"`
	DB    struct {
		Driver string `env:"DB_DRIVER" default:"sqlite"`
		DSN    string `env:"DB_DSN" default:":memory:"`
	}
}

func TestLoadDefaultsAndNested(t *testing.T) {
	t.Parallel()

	env := map[string]string{
		"APP_PORT":  "9090",
		"APP_DEBUG": "true",
		"DB_DRIVER": "postgres",
	}
	cfg, err := config.Load[testAppConfig](config.WithLookup(func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}))
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.Name != "Rapide" || cfg.Port != 9090 || !cfg.Debug || cfg.TTL != 5*time.Minute {
		t.Fatalf("unexpected top-level config: %+v", cfg)
	}
	if !slices.Equal(cfg.Hosts, []string{"localhost", "127.0.0.1"}) {
		t.Fatalf("unexpected Hosts: %v", cfg.Hosts)
	}
	if cfg.DB.Driver != "postgres" || cfg.DB.DSN != ":memory:" {
		t.Fatalf("unexpected nested DB config: %+v", cfg.DB)
	}
}

func TestLoadWithEnvFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")
	if err := os.WriteFile(envPath, []byte("# comment\nAPP_NAME=\"Alphyx\"\nAPP_PORT=4000\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load[testAppConfig](
		config.WithEnvFile(envPath),
		config.WithLookup(func(k string) (string, bool) {
			if k == "APP_PORT" {
				return "7070", true // real env overrides .env
			}
			return "", false
		}),
	)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.Name != "Alphyx" {
		t.Fatalf("expected Name from .env, got %q", cfg.Name)
	}
	if cfg.Port != 7070 {
		t.Fatalf("expected real env override Port=7070, got %d", cfg.Port)
	}
}
