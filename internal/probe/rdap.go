package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const rdapBootstrapURL = "https://data.iana.org/rdap/dns.json"

// rdapBootstrap maps a TLD to its RDAP base URLs. The IANA file is fetched
// once and kept for a day; registries change rarely.
type rdapBootstrap struct {
	mu       sync.Mutex
	services map[string][]string
	fetched  time.Time
}

type bootstrapDocument struct {
	Services [][][]string `json:"services"`
}

type rdapDomain struct {
	LDHName  string       `json:"ldhName"`
	Status   []string     `json:"status"`
	Events   []rdapEvent  `json:"events"`
	Entities []rdapEntity `json:"entities"`
}

type rdapEvent struct {
	Action string `json:"eventAction"`
	Date   string `json:"eventDate"`
}

type rdapEntity struct {
	Roles      []string          `json:"roles"`
	VCardArray []json.RawMessage `json:"vcardArray"`
}

// rdapExpiry returns the expiry time and registrar from an RDAP domain object.
func rdapExpiry(body []byte) (time.Time, string, error) {
	var doc rdapDomain
	if err := json.Unmarshal(body, &doc); err != nil {
		return time.Time{}, "", fmt.Errorf("rdap: decode: %w", err)
	}

	var expiry time.Time
	for _, event := range doc.Events {
		if !strings.EqualFold(event.Action, "expiration") {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, event.Date)
		if err != nil {
			return time.Time{}, "", fmt.Errorf("rdap: parse expiration %q: %w", event.Date, err)
		}
		expiry = t
	}
	if expiry.IsZero() {
		return time.Time{}, "", fmt.Errorf("rdap: no expiration event")
	}

	return expiry, rdapRegistrar(doc.Entities), nil
}

func rdapRegistrar(entities []rdapEntity) string {
	for _, entity := range entities {
		isRegistrar := false
		for _, role := range entity.Roles {
			if strings.EqualFold(role, "registrar") {
				isRegistrar = true
			}
		}
		if !isRegistrar || len(entity.VCardArray) < 2 {
			continue
		}

		var properties [][]json.RawMessage
		if err := json.Unmarshal(entity.VCardArray[1], &properties); err != nil {
			continue
		}
		for _, property := range properties {
			if len(property) < 4 {
				continue
			}
			var name, value string
			if json.Unmarshal(property[0], &name) != nil || !strings.EqualFold(name, "fn") {
				continue
			}
			if json.Unmarshal(property[3], &value) == nil && value != "" {
				return strings.TrimSpace(value)
			}
		}
	}
	return ""
}

// tldBase returns the RDAP base URLs for a TLD. Some registries (for example
// .ci) run RDAP but are missing from the IANA bootstrap, so they are listed in
// rdapOverrides.
func (p *Prober) tldBase(ctx context.Context, tld string) []string {
	var overrides = map[string][]string{
		"ci": {"https://rdap.nic.ci/"},
	}
	if urls, ok := overrides[tld]; ok {
		return urls
	}

	p.bootstrap.mu.Lock()
	defer p.bootstrap.mu.Unlock()

	if time.Since(p.bootstrap.fetched) < 24*time.Hour && p.bootstrap.services != nil {
		return p.bootstrap.services[tld]
	}

	services, err := p.fetchBootstrap(ctx)
	if err != nil {
		p.log.Warn("RDAP bootstrap unavailable, using WHOIS only", "error", err)
		// Keep the previous table if there is one; otherwise only overrides
		// are available this round.
		return p.bootstrap.services[tld]
	}
	p.bootstrap.services = services
	p.bootstrap.fetched = time.Now()
	return services[tld]
}

func (p *Prober) fetchBootstrap(ctx context.Context) (map[string][]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rdapBootstrapURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	var doc bootstrapDocument
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBodySize)).Decode(&doc); err != nil {
		return nil, err
	}

	services := make(map[string][]string)
	for _, service := range doc.Services {
		if len(service) < 2 {
			continue
		}
		urls := make([]string, 0, len(service[1]))
		for _, u := range service[1] {
			u = strings.TrimRight(u, "/") + "/"
			// Prefer HTTPS when a registry publishes both.
			if strings.HasPrefix(u, "https://") {
				urls = append([]string{u}, urls...)
			} else {
				urls = append(urls, u)
			}
		}
		for _, tld := range service[0] {
			services[strings.ToLower(tld)] = urls
		}
	}
	return services, nil
}

func (p *Prober) rdapExpiry(ctx context.Context, base, domain string) (time.Time, string, error) {
	endpoint, err := url.JoinPath(base, "domain", domain)
	if err != nil {
		return time.Time{}, "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return time.Time{}, "", err
	}
	req.Header.Set("Accept", "application/rdap+json")

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return time.Time{}, "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodySize))
	if err != nil {
		return time.Time{}, "", err
	}
	if resp.StatusCode != http.StatusOK {
		return time.Time{}, "", fmt.Errorf("rdap: %s returned HTTP %d", endpoint, resp.StatusCode)
	}

	return rdapExpiry(body)
}
