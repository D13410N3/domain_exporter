package main

import (
	"encoding/json"
	"fmt"
	"io/ioutil"
	"log"
	"net/http"
	"os"
	"sync"
	"time"
	"unicode"

	"github.com/gorilla/mux"
	"github.com/joho/godotenv"
)

type Zone struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

type CloudflareApiResponse struct {
	Result []Zone `json:"result"`
}

type WhoisResult struct {
	DomainName     string   `json:"domain_name"`
	Registrar      string   `json:"registrar"`
	CreationDate   string   `json:"creation_date"`
	ExpirationDate string   `json:"expiration_date"`
	NameServers    []string `json:"name_servers"`
	Status         string   `json:"status"`
	Emails         []string `json:"emails"`
	Org            string   `json:"org"`
}

type WhoisApiResponse struct {
	Result  interface{} `json:"result"`
	Message string      `json:"message"`
}

type DomainCache struct {
	mu      sync.RWMutex
	domains map[string]int64 // domain -> expiry timestamp
}

func NewDomainCache() *DomainCache {
	return &DomainCache{
		domains: make(map[string]int64),
	}
}

func main() {
	godotenv.Load()

	listenAddr := os.Getenv("LISTEN_ADDR")
	if listenAddr == "" {
		listenAddr = "127.0.0.1"
	}

	listenPort := os.Getenv("LISTEN_PORT")
	if listenPort == "" {
		listenPort = "9988"
	}

	cfToken := os.Getenv("CF_TOKEN")
	if cfToken == "" {
		log.Fatal("CF_TOKEN environment variable is not set")
	}

	apiKey := os.Getenv("APIKEY")
	if apiKey == "" {
		log.Fatal("APIKEY environment variable is not set")
	}

	// Initialize domain cache
	cache := NewDomainCache()

	// Start background scheduler
	go startDomainScheduler(cfToken, apiKey, cache)

	// Initial fetch
	go func() {
		log.Println("Performing initial domain data fetch...")
		fetchAndCacheDomains(cfToken, apiKey, cache)
	}()

	router := mux.NewRouter()
	router.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)

		cache.mu.RLock()
		defer cache.mu.RUnlock()

		for domain, expiryTime := range cache.domains {
			fmt.Fprintf(w, "domain_expiry_time{domain=\"%s\"} %d\n", domain, expiryTime)
		}
	})

	log.Printf("Starting web server on %s:%s\n", listenAddr, listenPort)
	log.Fatal(http.ListenAndServe(listenAddr+":"+listenPort, router))
}

func startDomainScheduler(cfToken, apiKey string, cache *DomainCache) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()

	for range ticker.C {
		log.Println("Scheduled domain data fetch started...")
		fetchAndCacheDomains(cfToken, apiKey, cache)
	}
}

func fetchAndCacheDomains(cfToken, apiKey string, cache *DomainCache) {
	zones, err := fetchZones(cfToken)
	if err != nil {
		log.Printf("Failed to fetch zones: %v\n", err)
		return
	}

	log.Printf("Fetched %d zones from Cloudflare\n", len(zones))

	for _, zone := range zones {
		if !isLatinDomain(zone.Name) {
			log.Printf("Skipping non-Latin domain: %s\n", zone.Name)
			continue
		}

		expiryTime, err := getExpiryTimeFromAPI(zone.Name, apiKey)
		if err != nil {
			log.Printf("Failed to get expiry time for domain %s: %v\n", zone.Name, err)
			continue
		}

		cache.mu.Lock()
		cache.domains[zone.Name] = expiryTime
		cache.mu.Unlock()

		log.Printf("Updated expiry time for domain %s: %d\n", zone.Name, expiryTime)

		// Rate limiting - wait 1 second between API calls
		time.Sleep(1 * time.Second)
	}

	log.Printf("Domain data fetch completed. Cached %d domains\n", len(cache.domains))
}

func fetchZones(cfToken string) ([]Zone, error) {
	client := &http.Client{}
	req, err := http.NewRequest("GET", "https://api.cloudflare.com/client/v4/zones?per_page=50", nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfToken)

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var apiResponse CloudflareApiResponse
	err = json.Unmarshal(body, &apiResponse)
	if err != nil {
		return nil, err
	}

	return apiResponse.Result, nil
}

func isLatinDomain(domain string) bool {
	for _, r := range domain {
		if r > unicode.MaxLatin1 {
			return false
		}
	}
	return true
}

func getExpiryTimeFromAPI(domain, apiKey string) (int64, error) {
	client := &http.Client{
		Timeout: 30 * time.Second,
	}

	url := fmt.Sprintf("https://api.apilayer.com/whois/query?domain=%s", domain)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return 0, fmt.Errorf("failed to create request: %v", err)
	}

	req.Header.Set("apikey", apiKey)

	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("failed to make API request: %v", err)
	}
	defer resp.Body.Close()

	body, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		return 0, fmt.Errorf("failed to read response body: %v", err)
	}

	var apiResponse WhoisApiResponse
	err = json.Unmarshal(body, &apiResponse)
	if err != nil {
		return 0, fmt.Errorf("failed to unmarshal response: %v", err)
	}

	// Check if TLD is not supported
	if apiResponse.Result == "error" {
		return 0, fmt.Errorf("TLD not supported: %s", apiResponse.Message)
	}

	// Parse the result as WhoisResult
	resultBytes, err := json.Marshal(apiResponse.Result)
	if err != nil {
		return 0, fmt.Errorf("failed to marshal result: %v", err)
	}

	var whoisResult WhoisResult
	err = json.Unmarshal(resultBytes, &whoisResult)
	if err != nil {
		return 0, fmt.Errorf("failed to unmarshal whois result: %v", err)
	}

	if whoisResult.ExpirationDate == "" {
		return 0, fmt.Errorf("expiration date not found in response")
	}

	// Parse the expiration date
	// Try different date formats
	var expiryDate time.Time
	dateFormats := []string{
		"2006-01-02 15:04:05",
		time.RFC3339,
		"2006-01-02T15:04:05Z",
		"2006-01-02",
	}

	for _, format := range dateFormats {
		expiryDate, err = time.Parse(format, whoisResult.ExpirationDate)
		if err == nil {
			break
		}
	}

	if err != nil {
		return 0, fmt.Errorf("failed to parse expiration date '%s': %v", whoisResult.ExpirationDate, err)
	}

	return expiryDate.Unix(), nil
}
