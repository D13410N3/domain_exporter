# AGENTS.md

## Purpose

`domain-exporter` answers "when does this domain expire?" as Prometheus
metrics. It is read-only: it enumerates Cloudflare zones and queries public
RDAP/WHOIS servers. It never changes DNS, zones or registrations.

## Invariants

- The domain inventory is the Cloudflare zone list plus `DOMAINS`. When the
  Cloudflare API fails, keep the previous inventory so alerting does not stop.
- Prefer RDAP over WHOIS. WHOIS is a fallback for registries without RDAP.
- Preserve the metric names in `README.md`: the PrometheusRule in
  `talos/yamls/monitoring/alerts/domains.yaml` depends on them.
- Never emit `domain_expiry_*` for a domain without a known date, and never
  drop a previously known date just because one probe failed. `probe_success`
  and `probe_last_success_timestamp_seconds` tell the freshness story.
- Every outbound request has a timeout and a bounded response body.
- Never log tokens or full registry responses. Log domain names, sources and
  stable error strings.
- Keep the `FALLBACK_DNS` behaviour: the cluster resolver in front of the pod
  does not resolve some registry WHOIS hosts (`whois.nic.im`), public DNS does.

## Layout

```text
cmd/domain-exporter/   entry point, wiring, graceful shutdown
internal/config/       environment parsing
internal/source/       Cloudflare zone inventory
internal/probe/        RDAP bootstrap + lookups, WHOIS fallback and parsing
internal/refresh/      scheduled refresh loop, inventory merge
internal/state/        snapshot store
internal/exporter/     Prometheus collector over a snapshot
internal/server/       /metrics, /healthz, /readyz
```

## Validation

```sh
gofmt -w cmd internal
go vet ./...
go test -race ./...
go build ./...
```

## Versioning and deploy

Images are versioned by civersion and pushed to
`zot.onlineteam.ru/domain-exporter` by `./build.sh`. Talos manifests live in
`D13410N3/talos` under `yamls/monitoring/`; never apply them manually.
Update the image tag, commit both repositories, then verify:

```sh
kubectl -n monitoring rollout status deploy/domain-exporter
kubectl -n monitoring get pod -l app=domain-exporter
```
