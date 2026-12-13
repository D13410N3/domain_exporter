package probe

import (
	"context"
	"fmt"
	"io"
	"net"
	"regexp"
	"strings"
	"time"
)

// maxBodySize bounds WHOIS responses; the largest registry replies are well
// below this, the limit only protects the process from a misbehaving server.
const maxBodySize = 512 << 10

// builtinWhoisServers covers the TLDs this account actually uses plus a few
// common ones, so a normal refresh needs no IANA lookup. Unknown TLDs are
// resolved through whois.iana.org.
var builtinWhoisServers = map[string]string{
	"ru":  "whois.tcinet.ru",
	"su":  "whois.tcinet.ru",
	"рф":  "whois.tcinet.ru",
	"im":  "whois.nic.im",
	"ci":  "whois.nic.ci",
	"by":  "whois.cctld.by",
	"kz":  "whois.nic.kz",
	"ua":  "whois.ua",
	"com": "whois.verisign-grs.com",
	"net": "whois.verisign-grs.com",
	"org": "whois.pir.org",
	"io":  "whois.nic.io",
	"me":  "whois.nic.me",
	"ovh": "whois.nic.ovh",
}

var (
	expiryLineRE = regexp.MustCompile(`(?im)^\s*(registry expiry date|expiry date|expiration date|expiry|expires|expire|paid-till|renewal date|valid until)\s*:\s*(.+?)\s*$`)
	registrarRE  = regexp.MustCompile(`(?im)^\s*(?:registrar|sponsoring registrar)\s*:\s*(.+?)\s*$`)
	referRE      = regexp.MustCompile(`(?im)^\s*refer\s*:\s*(\S+)\s*$`)
)

// whoisExpiry parses an expiry timestamp and registrar out of a WHOIS reply.
func whoisExpiry(body, tld string) (time.Time, string, error) {
	match := expiryLineRE.FindStringSubmatch(body)
	if match == nil {
		return time.Time{}, "", fmt.Errorf("whois: no expiry field in response")
	}

	expiry, err := parseWhoisDate(match[2], tld)
	if err != nil {
		return time.Time{}, "", fmt.Errorf("whois: parse %q: %w", match[2], err)
	}

	var registrar string
	if m := registrarRE.FindStringSubmatch(body); m != nil {
		registrar = strings.TrimSpace(m[1])
	}
	return expiry, registrar, nil
}

// parseWhoisDate accepts the date shapes registries actually print. Numeric
// day/month dates are ambiguous; .im prints US order, most other registries
// print day-first, so the TLD decides which layout is tried first.
func parseWhoisDate(raw, tld string) (time.Time, error) {
	value := strings.TrimSpace(raw)
	value = strings.TrimSuffix(value, " (UTC)")
	value = strings.TrimSpace(value)

	usFirst := []string{
		"01/02/2006 15:04:05",
		"01/02/2006",
		"02/01/2006 15:04:05",
		"02/01/2006",
	}
	dayFirst := []string{
		"02/01/2006 15:04:05",
		"02/01/2006",
		"01/02/2006 15:04:05",
		"01/02/2006",
	}

	layouts := []string{
		time.RFC3339Nano,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02",
		"02.01.2006",
		"2006.01.02",
		"02-Jan-2006 15:04:05",
		"02-Jan-2006",
	}
	if strings.EqualFold(tld, "im") {
		layouts = append(layouts, usFirst...)
	} else {
		layouts = append(layouts, dayFirst...)
	}

	var lastErr error
	for _, layout := range layouts {
		t, err := time.Parse(layout, value)
		if err == nil {
			return t, nil
		}
		lastErr = err
	}
	return time.Time{}, lastErr
}

// whoisServer returns the registry WHOIS host for a TLD, asking IANA when the
// TLD is not in the built-in table.
func (p *Prober) whoisServer(ctx context.Context, tld string) string {
	if server, ok := builtinWhoisServers[tld]; ok {
		return server
	}

	p.serverMu.Lock()
	if server, ok := p.servers[tld]; ok {
		p.serverMu.Unlock()
		return server
	}
	p.serverMu.Unlock()

	body, err := p.whoisQuery(ctx, "whois.iana.org", tld)
	if err != nil {
		p.log.Debug("IANA WHOIS lookup failed", "tld", tld, "error", err)
		return ""
	}
	match := referRE.FindStringSubmatch(body)
	if match == nil {
		return ""
	}

	server := strings.TrimSpace(match[1])
	p.serverMu.Lock()
	p.servers[tld] = server
	p.serverMu.Unlock()
	return server
}

// whoisQuery sends one query to a WHOIS server on port 43.
func (p *Prober) whoisQuery(ctx context.Context, server, query string) (string, error) {
	ips, err := p.lookupHost(ctx, server)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", server, err)
	}

	dialer := net.Dialer{Timeout: p.timeout}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(ips[0], "43"))
	if err != nil {
		return "", fmt.Errorf("dial %s: %w", server, err)
	}
	defer conn.Close()

	deadline := time.Now().Add(p.timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return "", err
	}

	if _, err := fmt.Fprintf(conn, "%s\r\n", query); err != nil {
		return "", err
	}

	body, err := io.ReadAll(io.LimitReader(conn, maxBodySize))
	if err != nil {
		return "", fmt.Errorf("read %s: %w", server, err)
	}
	if len(body) == 0 {
		return "", fmt.Errorf("%s returned an empty response", server)
	}
	return string(body), nil
}

// lookupHost resolves a host, retrying with the public fallback resolver. The
// cluster DNS in front of this exporter does not resolve some registry hosts
// (whois.nic.im, whois.nic.ci) even though public DNS does.
func (p *Prober) lookupHost(ctx context.Context, host string) ([]string, error) {
	ips, err := net.DefaultResolver.LookupHost(ctx, host)
	if err == nil && len(ips) > 0 {
		return ips, nil
	}
	if p.fallbackDNS == "" {
		return nil, err
	}

	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			d := net.Dialer{Timeout: 5 * time.Second}
			return d.DialContext(ctx, "udp", p.fallbackDNS)
		},
	}
	fallback, fallbackErr := resolver.LookupHost(ctx, host)
	if fallbackErr == nil && len(fallback) > 0 {
		return fallback, nil
	}
	if err == nil {
		err = fallbackErr
	}
	return nil, err
}
