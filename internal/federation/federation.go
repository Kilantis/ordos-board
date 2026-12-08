// Package federation verifies external identity tokens against configured issuers.
package federation

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/access/store"
)

// cacheTTL is the hard upper bound on how long a fetched key set is trusted
// without a refresh, regardless of any Cache-Control the issuer sent.
const cacheTTL = 10 * time.Minute

// minRefreshInterval throttles a refresh triggered by an unrecognized kid, so
// a hostile token cannot force unbounded refetching by cycling kids.
const minRefreshInterval = 30 * time.Second

// cacheEntry is one federation's last fetched, validated key set.
type cacheEntry struct {
	mu                             sync.Mutex
	issuer, discoveryURL, caBundle string
	keys                           map[string]jose.JSONWebKey
	fetchedAt                      time.Time
	lastAttempt                    time.Time
}

// Verifier checks external tokens and caches each issuer's public keys.
type Verifier struct {
	accounts *store.Store
	now      func() time.Time

	mu      sync.Mutex
	entries map[string]*cacheEntry
}

// NewVerifier builds a Verifier. now defaults to time.Now.
func NewVerifier(accounts *store.Store, now func() time.Time) *Verifier {
	if now == nil {
		now = time.Now
	}
	return &Verifier{accounts: accounts, now: now, entries: map[string]*cacheEntry{}}
}

// Invalidate discards cached keys after a configuration change.
func (v *Verifier) Invalidate(federationID string) {
	v.mu.Lock()
	delete(v.entries, federationID)
	v.mu.Unlock()
}

// LooksLikeJWS selects JWT verification; ordos-board bearer tokens contain no dots.
func LooksLikeJWS(token string) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
	}
	return true
}

// keysFor serializes and throttles refreshes for each configured issuer.
func (v *Verifier) keysFor(ctx context.Context, f store.FederationInfo, kid string) (map[string]jose.JSONWebKey, error) {
	v.mu.Lock()
	entry := v.entries[f.ID]
	if entry == nil {
		entry = &cacheEntry{}
		v.entries[f.ID] = entry
	}
	v.mu.Unlock()
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.issuer != f.Issuer || entry.discoveryURL != f.DiscoveryURL || entry.caBundle != f.CABundle {
		entry.issuer, entry.discoveryURL, entry.caBundle = f.Issuer, f.DiscoveryURL, f.CABundle
		entry.keys = nil
		entry.fetchedAt, entry.lastAttempt = time.Time{}, time.Time{}
	}
	now := v.now()
	_, known := entry.keys[kid]
	if known && now.Sub(entry.fetchedAt) < cacheTTL {
		return entry.keys, nil
	}
	if now.Sub(entry.lastAttempt) < minRefreshInterval {
		return nil, access.ErrCredentials
	}
	entry.lastAttempt = now
	keys, err := fetchJWKS(ctx, f)
	if err != nil {
		return nil, err
	}
	entry.keys, entry.fetchedAt = keys, v.now()
	return keys, nil
}
