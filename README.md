# domain_exporter

Prometheus exporter for domain registration expiration dates. It answers one
question: *when does each domain expire?* — so a forgotten renewal turns into
an alert instead of a lost domain.

The domain list is the Cloudflare zone inventory of the account, plus an
optional static list. Expiration dates are read from the authoritative
registries:

1. **RDAP** (`data.iana.org/rdap/dns.json` bootstrap) when the TLD publishes it.
   This covers `.ovh`, `.ci` and most gTLDs.
2. **WHOIS** (port 43) as a fallback, with a small built-in server table for
   `.ru`/`.su`/`.im`/`.ci` and an IANA `refer:` lookup for anything else.

No paid API is involved. Results are cached and refreshed on an interval
(default `6h`), so Prometheus scrapes never wait on a registry.

## Metrics

| Metric | Labels | Description |
| --- | --- | --- |
| `domain_expiry_timestamp_seconds` | `domain` | Unix timestamp of the expiration date |
| `domain_expiry_days` | `domain` | Days until expiration, negative after expiry |
| `domain_probe_success` | `domain` | `1` if the last lookup succeeded |
| `domain_probe_duration_seconds` | `domain` | Duration of the last lookup |
| `domain_probe_last_success_timestamp_seconds` | `domain` | When the lookup last succeeded |
| `domain_info` | `domain`, `registrar`, `source` | Always `1`; registrar and `rdap`/`whois` |
| `domain_exporter_domains` | | Number of tracked domains |
| `domain_exporter_last_refresh_timestamp_seconds` | | Last completed refresh |
| `domain_exporter_last_refresh_success` | | `1` if the domain list was enumerated |
| `domain_exporter_build_info` | `version` | Build information |

If a probe fails, the last known expiration date is kept and
`domain_probe_success` drops to `0`; the value is marked stale by
`domain_probe_last_success_timestamp_seconds` instead of disappearing.

## Configuration

| Variable | Default | Description |
| --- | --- | --- |
| `CF_TOKEN` | — | Cloudflare API token with `Zone:Read` (domain source) |
| `CF_API_URL` | `https://api.cloudflare.com/client/v4` | Cloudflare API base |
| `DOMAINS` | — | Extra domains, comma separated (works without Cloudflare) |
| `LISTEN_ADDR` | `0.0.0.0` | Listen address |
| `LISTEN_PORT` | `9988` | Listen port |
| `REFRESH_INTERVAL` | `6h` | How often to re-probe every domain |
| `PROBE_TIMEOUT` | `20s` | Timeout for one domain lookup |
| `PROBE_DELAY` | `500ms` | Pause between domains to be polite to registries |
| `FALLBACK_DNS` | `1.1.1.1:53` | Resolver used when cluster DNS cannot resolve a WHOIS host |
| `DOMAIN_EXPORTER_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |

Endpoints: `/metrics`, `/healthz` (always `200` while the process is up),
`/readyz` (`503` until the first refresh completes).

## Build and run

```sh
make test
make build
cp .env.example .env   # fill CF_TOKEN
set -a; . ./.env; set +a
./domain-exporter
```

The container image is versioned through civersion and pushed to
`zot.onlineteam.ru/domain-exporter`:

```sh
DOCKER_HOST=tcp://docker-dind:2375 ./build.sh
```

## Kubernetes

Manifests live in `D13410N3/talos`:

- `yamls/monitoring/exporters/domain-exporter.yaml` — Deployment, Service and
  the Cloudflare token Secret;
- `yamls/monitoring/monitors/pod/domain-exporter.yaml` — PodMonitor;
- `yamls/monitoring/alerts/domains.yaml` — expiration and probe alerts.

Alerts fire at 20 days (warning), 7 days (critical), on failed probes and on a
stale exporter. All of them arrive through the usual `am-telegram` receiver.

## Notes

- The Cloudflare token is the same one Terraform uses (`terraform/cloudflare`);
  it is read-only for zones and DNS. Rotating it means updating the Secret in
  the talos manifest.
- A domain is only monitored if it exists as a Cloudflare zone or is listed in
  `DOMAINS`. That is intentional: the zone list is the inventory of domains we
  actually use.
- `.ci` RDAP is not in the IANA bootstrap yet, so it is listed explicitly in
  `internal/probe/rdap.go`.
