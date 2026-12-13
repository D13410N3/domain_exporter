package exporter

import (
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/d13410n3/domain-exporter/internal/state"
)

func TestCollect(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	store := state.New()
	store.Replace(map[string]state.Domain{
		"example.com": {
			Expiry:      now.Add(10 * 24 * time.Hour),
			HasExpiry:   true,
			Registrar:   "Example Registrar",
			Source:      "rdap",
			Success:     true,
			LastSuccess: now.Add(-time.Hour),
			Duration:    2 * time.Second,
		},
		"broken.ru": {
			Success:   false,
			LastError: "boom",
			Duration:  time.Second,
		},
	}, now, true)

	collector := New(store, "1.2.3")
	collector.now = func() time.Time { return now }

	registry := prometheus.NewRegistry()
	registry.MustRegister(collector)
	families, err := registry.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	byName := make(map[string]*dto.MetricFamily, len(families))
	for _, family := range families {
		byName[family.GetName()] = family
	}

	assertGauge(t, byName, "domain_expiry_days", map[string]string{"domain": "example.com"}, 10)
	assertGauge(t, byName, "domain_probe_success", map[string]string{"domain": "example.com"}, 1)
	assertGauge(t, byName, "domain_probe_success", map[string]string{"domain": "broken.ru"}, 0)
	assertGauge(t, byName, "domain_exporter_domains", nil, 2)
	assertGauge(t, byName, "domain_exporter_last_refresh_success", nil, 1)
	assertGauge(t, byName, "domain_exporter_build_info", map[string]string{"version": "1.2.3"}, 1)
	assertGauge(t, byName, "domain_info", map[string]string{"domain": "example.com", "registrar": "Example Registrar", "source": "rdap"}, 1)

	if got := findMetric(t, byName, "domain_probe_last_success_timestamp_seconds", map[string]string{"domain": "broken.ru"}); got != nil {
		t.Fatal("broken.ru must not report a successful probe timestamp")
	}
}

func assertGauge(t *testing.T, families map[string]*dto.MetricFamily, name string, labels map[string]string, want float64) {
	t.Helper()
	metric := findMetric(t, families, name, labels)
	if metric == nil {
		t.Fatalf("metric %s%v not found", name, labels)
	}
	if got := metric.GetGauge().GetValue(); got != want {
		t.Fatalf("metric %s%v = %v, want %v", name, labels, got, want)
	}
}

func findMetric(t *testing.T, families map[string]*dto.MetricFamily, name string, labels map[string]string) *dto.Metric {
	t.Helper()
	family, ok := families[name]
	if !ok {
		return nil
	}
	for _, metric := range family.GetMetric() {
		if labelsMatch(metric, labels) {
			return metric
		}
	}
	return nil
}

func labelsMatch(metric *dto.Metric, labels map[string]string) bool {
	actual := make(map[string]string, len(metric.GetLabel()))
	for _, pair := range metric.GetLabel() {
		actual[pair.GetName()] = pair.GetValue()
	}
	if len(actual) != len(labels) {
		return false
	}
	for name, value := range labels {
		if actual[name] != value {
			return false
		}
	}
	return true
}
