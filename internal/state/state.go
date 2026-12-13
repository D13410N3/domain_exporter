package state

import (
	"sync"
	"time"
)

// Domain is everything the exporter knows about one domain after the last
// probe. Expiry and LastSuccess are kept when a later probe fails, so a
// registry outage does not silently erase a known expiration date.
type Domain struct {
	Expiry      time.Time
	HasExpiry   bool
	Registrar   string
	Source      string
	Success     bool
	LastError   string
	LastSuccess time.Time
	Duration    time.Duration
}

// Snapshot is an immutable view of the store.
type Snapshot struct {
	Domains     map[string]Domain
	RefreshedAt time.Time
	RefreshOK   bool
	Refreshed   bool
}

// Store keeps the latest probe results for all domains.
type Store struct {
	mu          sync.RWMutex
	domains     map[string]Domain
	refreshedAt time.Time
	refreshOK   bool
	refreshed   bool
}

func New() *Store {
	return &Store{domains: make(map[string]Domain)}
}

// Replace swaps in the result of a complete refresh.
func (s *Store) Replace(domains map[string]Domain, at time.Time, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.domains = domains
	s.refreshedAt = at
	s.refreshOK = ok
	s.refreshed = true
}

func (s *Store) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	domains := make(map[string]Domain, len(s.domains))
	for name, d := range s.domains {
		domains[name] = d
	}
	return Snapshot{
		Domains:     domains,
		RefreshedAt: s.refreshedAt,
		RefreshOK:   s.refreshOK,
		Refreshed:   s.refreshed,
	}
}

func (s *Store) Refreshed() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.refreshed
}
