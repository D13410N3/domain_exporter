package refresh

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/d13410n3/domain-exporter/internal/config"
	"github.com/d13410n3/domain-exporter/internal/probe"
	"github.com/d13410n3/domain-exporter/internal/source"
	"github.com/d13410n3/domain-exporter/internal/state"
)

// Refresher periodically rebuilds the domain list and re-probes every domain.
type Refresher struct {
	cfg    config.Config
	prober *probe.Prober
	cf     *source.Cloudflare
	store  *state.Store
	log    *slog.Logger
}

func New(cfg config.Config, prober *probe.Prober, store *state.Store, logger *slog.Logger) *Refresher {
	var cf *source.Cloudflare
	if cfg.CloudflareToken != "" && cfg.CloudflareAPIURL != "" {
		cf = source.NewCloudflare(cfg.CloudflareToken, cfg.CloudflareAPIURL)
	}
	return &Refresher{cfg: cfg, prober: prober, cf: cf, store: store, log: logger}
}

// Run refreshes once immediately and then on every interval until ctx ends.
func (r *Refresher) Run(ctx context.Context) {
	r.Refresh(ctx)

	ticker := time.NewTicker(r.cfg.RefreshInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.Refresh(ctx)
		}
	}
}

// Refresh probes every known domain and swaps the store only when the whole
// pass is complete, so a scrape never observes a half-updated set.
func (r *Refresher) Refresh(ctx context.Context) {
	start := time.Now()
	domains, listOK := r.domainList(ctx)
	if len(domains) == 0 {
		r.log.Error("no domains to monitor; check CF_TOKEN and DOMAINS")
		return
	}

	previous := r.store.Snapshot().Domains
	next := make(map[string]state.Domain, len(domains))
	failed := 0

	for i, domain := range domains {
		if ctx.Err() != nil {
			return
		}

		result := r.prober.Probe(ctx, domain)
		d := state.Domain{Duration: result.Duration}
		if result.Err == nil {
			d.Expiry = result.Expiry
			d.HasExpiry = true
			d.Registrar = result.Registrar
			d.Source = result.Source
			d.Success = true
			d.LastSuccess = time.Now()
		} else {
			failed++
			if old, ok := previous[domain]; ok {
				// Keep the last known date; the probe_failed alert covers
				// the fact that this value is no longer fresh.
				d.Expiry = old.Expiry
				d.HasExpiry = old.HasExpiry
				d.Registrar = old.Registrar
				d.Source = old.Source
				d.LastSuccess = old.LastSuccess
			}
			d.LastError = result.Err.Error()
			r.log.Warn("domain probe failed", "domain", domain, "error", result.Err)
		}

		next[domain] = d

		if i < len(domains)-1 && !sleep(ctx, r.cfg.ProbeDelay) {
			return
		}
	}

	r.store.Replace(next, time.Now(), listOK)
	r.log.Info("refresh completed",
		"domains", len(next),
		"failed", failed,
		"list_ok", listOK,
		"duration", time.Since(start),
	)
}

// domainList merges the Cloudflare zones with the static DOMAINS. When the API
// call fails the previous inventory is kept so a Cloudflare outage does not
// drop every alert.
func (r *Refresher) domainList(ctx context.Context) ([]string, bool) {
	set := make(map[string]struct{})
	for _, domain := range r.cfg.ExtraDomains {
		set[domain] = struct{}{}
	}

	ok := true
	if r.cf != nil {
		zones, err := r.cf.Zones(ctx)
		if err != nil {
			ok = false
			r.log.Error("cannot list Cloudflare zones, keeping the previous domain list", "error", err)
			for domain := range r.store.Snapshot().Domains {
				set[domain] = struct{}{}
			}
		} else {
			for _, zone := range zones {
				name := normalize(zone)
				if name != "" {
					set[name] = struct{}{}
				}
			}
		}
	}

	domains := make([]string, 0, len(set))
	for domain := range set {
		domains = append(domains, domain)
	}
	sort.Strings(domains)
	return domains, ok
}

func normalize(domain string) string {
	domain = strings.ToLower(strings.TrimSpace(domain))
	return strings.TrimSuffix(domain, ".")
}

func sleep(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return true
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
