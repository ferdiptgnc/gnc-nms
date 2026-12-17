// Package config loads GNC NMS settings from environment variables.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config holds runtime settings.
type Config struct {
	DatabaseURL   string
	VMURL         string
	Listen        string
	SecretKey     []byte
	AdminEmail    string
	AdminPassword string
	PollInterval  time.Duration
	PollWorkers   int
}

func env(k, def string) string {
	if v, ok := os.LookupEnv(k); ok && v != "" {
		return v
	}
	return def
}

// Load reads configuration from the environment and validates it.
func Load() (Config, error) {
	c := Config{
		DatabaseURL:   env("GNC_DATABASE_URL", ""),
		VMURL:         env("GNC_VM_URL", "http://127.0.0.1:8428"),
		Listen:        env("GNC_LISTEN", ":8080"),
		AdminEmail:    env("GNC_ADMIN_EMAIL", ""),
		AdminPassword: env("GNC_ADMIN_PASSWORD", ""),
	}
	if c.DatabaseURL == "" {
		return c, errors.New("GNC_DATABASE_URL is required")
	}
	key, err := base64.StdEncoding.DecodeString(env("GNC_SECRET_KEY", ""))
	if err != nil {
		return c, fmt.Errorf("GNC_SECRET_KEY must be base64: %w", err)
	}
	if len(key) != 32 {
		return c, fmt.Errorf("GNC_SECRET_KEY must decode to 32 bytes, got %d", len(key))
	}
	c.SecretKey = key
	if c.PollInterval, err = time.ParseDuration(env("GNC_POLL_INTERVAL", "60s")); err != nil || c.PollInterval < time.Second {
		return c, fmt.Errorf("invalid GNC_POLL_INTERVAL")
	}
	if c.PollWorkers, err = strconv.Atoi(env("GNC_POLL_WORKERS", "64")); err != nil || c.PollWorkers < 1 {
		return c, fmt.Errorf("invalid GNC_POLL_WORKERS")
	}
	return c, nil
}
