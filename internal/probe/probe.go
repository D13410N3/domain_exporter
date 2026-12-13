package probe

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Result is the outcome of probing one domain.
type Result struct {
	Domain    string
	Expiry    time.Time
	Registrar string
	Source    string
	Duration  time.Duration
	Err       error
}

// Prober looks up domain expiration dates, preferring RDAP and falling back to
// WHOIS when a registry has no RDAP endpoint.
type Prober struct {
	httpClient  *http.Client
	timeout     time.Duration
	fallbackDNS string
	log         *slog.Logger

	bootstrap rdapBootstrap

	serverMu sync.Mutex
	servers  map[string]string
}

func New(timeout time.Duration, fallbackDNS string, logger *slog.Logger) *Prober {
	return &Prober{
		httpClient: &http.Client{
			Timeout: timeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return http.ErrUseLastResponse
				}
				return nil
			},
		},
		timeout:     timeout,
		fallbackDNS: fallbackDNS,
		log:         logger,
		servers:     make(map[string]string),
	}
}

// Probe resolves the expiration date of one domain.
func (p *Prober) Probe(ctx context.Context, domain string) Result {
	start := time.Now()
	res := Result{Domain: domain}

	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	tld := tldOf(domain)
	var rdapErr error

	if bases := p.tldBase(ctx, tld); len(bases) > 0 {
		for _, base := range bases {
			expiry, registrar, err := p.rdapExpiry(ctx, base, domain)
			if err == nil {
				res.Expiry = expiry
				res.Registrar = registrar
				res.Source = "rdap"
				res.Duration = time.Since(start)
				return res
			}
			rdapErr = err
		}
		p.log.Debug("RDAP failed, falling back to WHOIS", "domain", domain, "error", rdapErr)
	}

	server := p.whoisServer(ctx, tld)
	if server == "" {
		if rdapErr != nil {
			res.Err = rdapErr
		} else {
			res.Err = errNoLookup(domain)
		}
		res.Duration = time.Since(start)
		return res
	}

	body, err := p.whoisQuery(ctx, server, domain)
	if err != nil {
		res.Err = err
		res.Duration = time.Since(start)
		return res
	}

	expiry, registrar, err := whoisExpiry(body, tld)
	if err != nil {
		res.Err = err
		res.Duration = time.Since(start)
		return res
	}

	res.Expiry = expiry
	res.Registrar = registrar
	res.Source = "whois"
	res.Duration = time.Since(start)
	return res
}

func tldOf(domain string) string {
	domain = strings.TrimSuffix(strings.ToLower(domain), ".")
	if i := strings.LastIndex(domain, "."); i >= 0 && i < len(domain)-1 {
		return domain[i+1:]
	}
	return domain
}

type lookupError string

func (e lookupError) Error() string { return string(e) }

func errNoLookup(domain string) error {
	return lookupError("no RDAP or WHOIS endpoint known for " + domain)
}
