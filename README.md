# domain_exporter

A Prometheus metrics exporter that fetches domain expiration dates for domains managed in Cloudflare.

## Features

- Fetches domains from Cloudflare API
- Uses APILayer WHOIS API for reliable domain expiration checking
- Caches domain data and refreshes every 24 hours
- Serves Prometheus metrics at `/metrics` endpoint
- Handles TLD not supported errors gracefully
- No external dependencies (no shell commands)

## Setup

1. Copy `.env.example` to `.env` and configure:
   ```bash
   cp .env.example .env
   ```

2. Set required environment variables:
   - `CF_TOKEN`: Cloudflare API token (get from https://dash.cloudflare.com/profile/api-tokens)
   - `APIKEY`: APILayer WHOIS API key (get from https://apilayer.com/marketplace/whois-api)
   - `LISTEN_ADDR`: Server listen address (optional, default: 127.0.0.1)
   - `LISTEN_PORT`: Server listen port (optional, default: 9988)

3. Build and run:
   ```bash
   go build -o domain_exporter .
   ./domain_exporter
   ```

## How it works

1. On startup, the application fetches all domains from your Cloudflare account
2. For each Latin-script domain, it queries the APILayer WHOIS API for expiration date
3. Domain data is cached in memory and refreshed every 24 hours in the background
4. The `/metrics` endpoint serves cached data in Prometheus format:
   ```
   domain_expiry_time{domain="example.com"} 1672531200
   ```

## API Rate Limiting

The application includes a 1-second delay between API calls to respect rate limits.
