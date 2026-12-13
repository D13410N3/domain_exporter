package config

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("CF_TOKEN", "token")
	t.Setenv("LISTEN_ADDR", "")
	t.Setenv("LISTEN_PORT", "")
	t.Setenv("DOMAINS", "")
	t.Setenv("REFRESH_INTERVAL", "")
	t.Setenv("PROBE_TIMEOUT", "")
	t.Setenv("PROBE_DELAY", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ListenAddr != "0.0.0.0" || cfg.ListenPort != 9988 {
		t.Fatalf("unexpected listen config: %+v", cfg)
	}
	if cfg.RefreshInterval != 6*time.Hour {
		t.Fatalf("refresh interval = %s", cfg.RefreshInterval)
	}
	if cfg.ProbeTimeout != 20*time.Second {
		t.Fatalf("probe timeout = %s", cfg.ProbeTimeout)
	}
	if cfg.CloudflareAPIURL != "https://api.cloudflare.com/client/v4" {
		t.Fatalf("api url = %q", cfg.CloudflareAPIURL)
	}
}

func TestLoadDomains(t *testing.T) {
	t.Setenv("CF_TOKEN", "")
	t.Setenv("DOMAINS", " Example.COM,*.foo.ru,\nexample.com, bar.ovh. ")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := []string{"example.com", "foo.ru", "bar.ovh"}
	if !reflect.DeepEqual(cfg.ExtraDomains, want) {
		t.Fatalf("domains = %#v, want %#v", cfg.ExtraDomains, want)
	}
	if cfg.CloudflareAPIURL != "" {
		t.Fatalf("api url should be empty without a token, got %q", cfg.CloudflareAPIURL)
	}
}

func TestLoadRequiresSource(t *testing.T) {
	t.Setenv("CF_TOKEN", "")
	t.Setenv("DOMAINS", "")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "CF_TOKEN") {
		t.Fatalf("expected a source error, got %v", err)
	}
}

func TestLoadRejectsBadValues(t *testing.T) {
	t.Setenv("CF_TOKEN", "token")
	for _, tc := range []struct{ key, value string }{
		{"LISTEN_PORT", "not-a-port"},
		{"LISTEN_PORT", "70000"},
		{"REFRESH_INTERVAL", "10s"},
		{"PROBE_TIMEOUT", "500ms"},
		{"PROBE_TIMEOUT", "5m"},
		{"FALLBACK_DNS", "1.1.1.1"},
	} {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			t.Setenv(tc.key, tc.value)
			if _, err := Load(); err == nil {
				t.Fatalf("%s=%s should fail", tc.key, tc.value)
			}
		})
	}
}
