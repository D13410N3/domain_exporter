package source

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// maxBodySize bounds every response read from the Cloudflare API.
const maxBodySize = 4 << 20

// Cloudflare lists the zones of one account. Only the names are used: the
// zone list is the authoritative inventory of domains this account runs.
type Cloudflare struct {
	Token   string
	BaseURL string
	Client  *http.Client
}

type zonesResponse struct {
	Success    bool `json:"success"`
	Errors     []cfError
	Result     []cfZone `json:"result"`
	ResultInfo struct {
		Page       int `json:"page"`
		TotalPages int `json:"total_pages"`
	} `json:"result_info"`
}

type cfError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type cfZone struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

func NewCloudflare(token, baseURL string) *Cloudflare {
	return &Cloudflare{
		Token:   token,
		BaseURL: strings.TrimRight(baseURL, "/"),
		Client:  &http.Client{Timeout: 30 * time.Second},
	}
}

// Zones returns every zone name in the account, following pagination.
func (c *Cloudflare) Zones(ctx context.Context) ([]string, error) {
	if c.Token == "" {
		return nil, fmt.Errorf("cloudflare: empty API token")
	}

	var names []string
	for page := 1; ; page++ {
		var resp zonesResponse
		if err := c.get(ctx, page, &resp); err != nil {
			return nil, err
		}
		if !resp.Success {
			var parts []string
			for _, e := range resp.Errors {
				parts = append(parts, fmt.Sprintf("%d: %s", e.Code, e.Message))
			}
			return nil, fmt.Errorf("cloudflare: zones request failed: %s", strings.Join(parts, "; "))
		}

		for _, z := range resp.Result {
			if z.Name != "" {
				names = append(names, z.Name)
			}
		}

		// Older API responses omit result_info; then a short page ends the loop.
		if resp.ResultInfo.TotalPages > 0 {
			if page >= resp.ResultInfo.TotalPages {
				break
			}
		} else if len(resp.Result) < 50 {
			break
		}
		if len(resp.Result) == 0 {
			break
		}
	}

	return names, nil
}

func (c *Cloudflare) get(ctx context.Context, page int, out any) error {
	url := fmt.Sprintf("%s/zones?per_page=50&page=%d", c.BaseURL, page)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("cloudflare: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/json")

	resp, err := c.Client.Do(req)
	if err != nil {
		return fmt.Errorf("cloudflare: zones request: %w", err)
	}
	defer resp.Body.Close()

	body := io.LimitReader(resp.Body, maxBodySize)
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(body)
		return fmt.Errorf("cloudflare: zones returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	if err := json.NewDecoder(body).Decode(out); err != nil {
		return fmt.Errorf("cloudflare: decode zones: %w", err)
	}
	return nil
}
