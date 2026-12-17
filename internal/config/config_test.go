package config

import (
	"encoding/base64"
	"testing"
	"time"
)

func key(n int) string { return base64.StdEncoding.EncodeToString(make([]byte, n)) }

func TestLoadDefaults(t *testing.T) {
	t.Setenv("GNC_DATABASE_URL", "postgres://x")
	t.Setenv("GNC_SECRET_KEY", key(32))
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != ":8080" || c.PollInterval != 60*time.Second || c.PollWorkers != 64 {
		t.Fatalf("defaults wrong: %+v", c)
	}
	if len(c.SecretKey) != 32 || c.DatabaseURL != "postgres://x" {
		t.Fatalf("values wrong: %+v", c)
	}
}

func TestLoadRejectsShortKey(t *testing.T) {
	t.Setenv("GNC_DATABASE_URL", "postgres://x")
	t.Setenv("GNC_SECRET_KEY", key(16))
	if _, err := Load(); err == nil {
		t.Fatal("expected error for 16-byte key")
	}
}

func TestLoadOverrides(t *testing.T) {
	t.Setenv("GNC_DATABASE_URL", "postgres://x")
	t.Setenv("GNC_SECRET_KEY", key(32))
	t.Setenv("GNC_POLL_INTERVAL", "30s")
	t.Setenv("GNC_POLL_WORKERS", "8")
	t.Setenv("GNC_LISTEN", ":9000")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.PollInterval != 30*time.Second || c.PollWorkers != 8 || c.Listen != ":9000" {
		t.Fatalf("overrides wrong: %+v", c)
	}
}
