package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is the complete exporter configuration, read from the environment.
type Config struct {
	ListenAddr string
	ListenPort int

	// Cloudflare is the source of the domain list. CF_TOKEN may be empty when
	// DOMAINS lists every domain explicitly.
	CloudflareToken  string
	CloudflareAPIURL string

	// ExtraDomains are domains that are not zones in the Cloudflare account
	// (or that should be monitored even if the API is unavailable).
	ExtraDomains []string

	RefreshInterval time.Duration
	ProbeTimeout    time.Duration
	ProbeDelay      time.Duration
	FallbackDNS     string
	LogLevel        string
}

// Load reads the configuration from the environment and applies defaults.
func Load() (Config, error) {
	port, err := strconv.Atoi(env("LISTEN_PORT", "9988"))
	if err != nil || port < 1 || port > 65535 {
		return Config{}, fmt.Errorf("LISTEN_PORT must be a valid TCP port, got %q", os.Getenv("LISTEN_PORT"))
	}

	refresh, err := durationEnv("REFRESH_INTERVAL", 6*time.Hour)
	if err != nil {
		return Config{}, err
	}
	if refresh < time.Minute {
		return Config{}, fmt.Errorf("REFRESH_INTERVAL must be at least 1m, got %s", refresh)
	}

	timeout, err := durationEnv("PROBE_TIMEOUT", 20*time.Second)
	if err != nil {
		return Config{}, err
	}
	if timeout < time.Second || timeout > 2*time.Minute {
		return Config{}, fmt.Errorf("PROBE_TIMEOUT must be between 1s and 2m, got %s", timeout)
	}

	delay, err := durationEnv("PROBE_DELAY", 500*time.Millisecond)
	if err != nil {
		return Config{}, err
	}

	fallbackDNS := env("FALLBACK_DNS", "1.1.1.1:53")
	if fallbackDNS != "" {
		if _, _, err := net.SplitHostPort(fallbackDNS); err != nil {
			return Config{}, fmt.Errorf("FALLBACK_DNS must be host:port, got %q", fallbackDNS)
		}
	}

	cfg := Config{
		ListenAddr:       env("LISTEN_ADDR", "0.0.0.0"),
		ListenPort:       port,
		CloudflareToken:  strings.TrimSpace(os.Getenv("CF_TOKEN")),
		CloudflareAPIURL: env("CF_API_URL", "https://api.cloudflare.com/client/v4"),
		ExtraDomains:     splitDomains(os.Getenv("DOMAINS")),
		RefreshInterval:  refresh,
		ProbeTimeout:     timeout,
		ProbeDelay:       delay,
		FallbackDNS:      fallbackDNS,
		LogLevel:         strings.ToLower(env("DOMAIN_EXPORTER_LOG_LEVEL", "info")),
	}

	if cfg.CloudflareToken == "" && len(cfg.ExtraDomains) == 0 {
		return Config{}, fmt.Errorf("either CF_TOKEN or DOMAINS must be set")
	}
	if cfg.CloudflareToken == "" && len(cfg.ExtraDomains) > 0 {
		cfg.CloudflareAPIURL = ""
	}

	return cfg, nil
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}

func durationEnv(key string, def time.Duration) (time.Duration, error) {
	raw := env(key, "")
	if raw == "" {
		return def, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return d, nil
}

func splitDomains(raw string) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\n' || r == '\t'
	}) {
		d := normalizeDomain(part)
		if d == "" {
			continue
		}
		if _, ok := seen[d]; ok {
			continue
		}
		seen[d] = struct{}{}
		out = append(out, d)
	}
	return out
}

func normalizeDomain(d string) string {
	d = strings.ToLower(strings.TrimSpace(d))
	d = strings.TrimPrefix(d, "*.")
	return strings.TrimSuffix(d, ".")
}
