package exporter

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/d13410n3/domain-exporter/internal/state"
)

// Collector turns the current state snapshot into Prometheus metrics at scrape
// time. Nothing is cached in collectors, so one scrape always sees one
// consistent snapshot.
type Collector struct {
	store   *state.Store
	version string
	now     func() time.Time

	expiry          *prometheus.Desc
	expiryDays      *prometheus.Desc
	probeSuccess    *prometheus.Desc
	probeDuration   *prometheus.Desc
	probeLastOK     *prometheus.Desc
	domainInfo      *prometheus.Desc
	domainsTotal    *prometheus.Desc
	lastRefresh     *prometheus.Desc
	refreshSuccess  *prometheus.Desc
	buildInfoMetric *prometheus.Desc
}

func New(store *state.Store, version string) *Collector {
	return &Collector{
		store:   store,
		version: version,
		now:     time.Now,
		expiry: prometheus.NewDesc(
			"domain_expiry_timestamp_seconds",
			"Unix timestamp when the domain registration expires.",
			[]string{"domain"}, nil,
		),
		expiryDays: prometheus.NewDesc(
			"domain_expiry_days",
			"Days until the domain registration expires (negative after expiry).",
			[]string{"domain"}, nil,
		),
		probeSuccess: prometheus.NewDesc(
			"domain_probe_success",
			"1 if the last expiration lookup for the domain succeeded, 0 otherwise.",
			[]string{"domain"}, nil,
		),
		probeDuration: prometheus.NewDesc(
			"domain_probe_duration_seconds",
			"Duration of the last expiration lookup for the domain.",
			[]string{"domain"}, nil,
		),
		probeLastOK: prometheus.NewDesc(
			"domain_probe_last_success_timestamp_seconds",
			"Unix timestamp of the last successful expiration lookup for the domain.",
			[]string{"domain"}, nil,
		),
		domainInfo: prometheus.NewDesc(
			"domain_info",
			"Domain metadata: registrar and the source of the expiration date.",
			[]string{"domain", "registrar", "source"}, nil,
		),
		domainsTotal: prometheus.NewDesc(
			"domain_exporter_domains",
			"Number of domains tracked by the exporter.",
			nil, nil,
		),
		lastRefresh: prometheus.NewDesc(
			"domain_exporter_last_refresh_timestamp_seconds",
			"Unix timestamp of the last completed refresh.",
			nil, nil,
		),
		refreshSuccess: prometheus.NewDesc(
			"domain_exporter_last_refresh_success",
			"1 if the last refresh enumerated the domain list successfully, 0 otherwise.",
			nil, nil,
		),
		buildInfoMetric: prometheus.NewDesc(
			"domain_exporter_build_info",
			"Exporter build information.",
			[]string{"version"}, nil,
		),
	}
}

func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.expiry
	ch <- c.expiryDays
	ch <- c.probeSuccess
	ch <- c.probeDuration
	ch <- c.probeLastOK
	ch <- c.domainInfo
	ch <- c.domainsTotal
	ch <- c.lastRefresh
	ch <- c.refreshSuccess
	ch <- c.buildInfoMetric
}

func (c *Collector) Collect(ch chan<- prometheus.Metric) {
	snap := c.store.Snapshot()
	now := c.now()

	ch <- prometheus.MustNewConstMetric(c.buildInfoMetric, prometheus.GaugeValue, 1, c.version)
	ch <- prometheus.MustNewConstMetric(c.domainsTotal, prometheus.GaugeValue, float64(len(snap.Domains)))

	if snap.Refreshed {
		ch <- prometheus.MustNewConstMetric(c.lastRefresh, prometheus.GaugeValue, float64(snap.RefreshedAt.Unix()))
		value := 0.0
		if snap.RefreshOK {
			value = 1
		}
		ch <- prometheus.MustNewConstMetric(c.refreshSuccess, prometheus.GaugeValue, value)
	}

	for domain, d := range snap.Domains {
		success := 0.0
		if d.Success {
			success = 1
		}
		ch <- prometheus.MustNewConstMetric(c.probeSuccess, prometheus.GaugeValue, success, domain)
		ch <- prometheus.MustNewConstMetric(c.probeDuration, prometheus.GaugeValue, d.Duration.Seconds(), domain)

		if d.HasExpiry {
			ch <- prometheus.MustNewConstMetric(c.expiry, prometheus.GaugeValue, float64(d.Expiry.Unix()), domain)
			days := d.Expiry.Sub(now).Hours() / 24
			ch <- prometheus.MustNewConstMetric(c.expiryDays, prometheus.GaugeValue, days, domain)
		}
		if !d.LastSuccess.IsZero() {
			ch <- prometheus.MustNewConstMetric(c.probeLastOK, prometheus.GaugeValue, float64(d.LastSuccess.Unix()), domain)
		}
		if d.Source != "" {
			ch <- prometheus.MustNewConstMetric(c.domainInfo, prometheus.GaugeValue, 1, domain, d.Registrar, d.Source)
		}
	}
}
