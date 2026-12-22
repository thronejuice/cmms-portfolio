// Package config reads settings from the environment and fails at boot when one is wrong.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	DatabaseURL string
	// FilesDir holds uploaded photos. Back it up together with the database.
	FilesDir string
	Addr     string
	// CookieSecure stays on unless the API is served over plain HTTP on a developer machine.
	CookieSecure bool
	SessionTTL   time.Duration
	// TrustedProxies may set X-Real-IP. Anyone else's header is ignored, or login limits could be dodged.
	TrustedProxies []string
}

func Load() (Config, error) {
	c := Config{DatabaseURL: os.Getenv("DATABASE_URL"), Addr: env("ADDR", ":8080"), FilesDir: env("FILES_DIR", "data/files")}
	var errs []error
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	var err error
	if c.CookieSecure, err = strconv.ParseBool(env("COOKIE_SECURE", "true")); err != nil {
		errs = append(errs, fmt.Errorf("COOKIE_SECURE: %w", err))
	}
	if c.SessionTTL, err = time.ParseDuration(env("SESSION_TTL", "12h")); err != nil || c.SessionTTL <= 0 {
		errs = append(errs, errors.New("SESSION_TTL must be a positive duration such as 12h"))
	}
	for _, p := range strings.Split(os.Getenv("TRUSTED_PROXIES"), ",") {
		if p = strings.TrimSpace(p); p != "" {
			c.TrustedProxies = append(c.TrustedProxies, p)
		}
	}
	return c, errors.Join(errs...)
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
