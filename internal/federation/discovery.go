package federation

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-jose/go-jose/v4"

	"code.kilantis.com/ordos-board/internal/access/store"
)

// The bounds on the discovery/JWKS fetch: a short timeout, a small body cap,
// and zero redirects followed. The URL is never taken from the token, only
// from the federation's own admin-configured issuer or discovery_url.
const (
	fetchTimeout  = 5 * time.Second
	maxFetchBytes = 64 * 1024
)

// allowedAlgorithms is the fixed server-side signature algorithm allowlist:
// never "none", never an HMAC algorithm (a symmetric alg would let anyone who
// can read the public JWKS forge tokens).
var allowedAlgorithms = []jose.SignatureAlgorithm{jose.RS256, jose.ES256, jose.EdDSA}
var allowedAlgorithmNames = []string{"RS256", "ES256", "EdDSA"}

type discoveryDocument struct {
	Issuer                           string   `json:"issuer"`
	JWKSURI                          string   `json:"jwks_uri"`
	IDTokenSigningAlgValuesSupported []string `json:"id_token_signing_alg_values_supported"`
}

// httpClientFor verifies TLS against system roots and any configured CA bundle.
func httpClientFor(f store.FederationInfo) (*http.Client, error) {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if f.CABundle != "" {
		if !pool.AppendCertsFromPEM([]byte(f.CABundle)) {
			return nil, fmt.Errorf("federation %s: ca bundle contains no usable PEM certificate", f.ID)
		}
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}
	return &http.Client{
		Timeout:   fetchTimeout,
		Transport: transport,
		// Zero redirects followed: the discovery/JWKS URL is exactly what the
		// federation's admin configuration names, nothing a redirect chose.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
}

// fetchBounded requires HTTPS, a successful response and a bounded body.
func fetchBounded(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	if !strings.HasPrefix(url, "https://") {
		return nil, fmt.Errorf("%s must be https: TLS verification is never skipped", url)
	}
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching %s: HTTP %d", url, response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxFetchBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxFetchBytes {
		return nil, fmt.Errorf("response from %s exceeds %d bytes", url, maxFetchBytes)
	}
	return body, nil
}

// fetchJWKS verifies discovery metadata and loads the issuer's public keys.
func fetchJWKS(ctx context.Context, f store.FederationInfo) (map[string]jose.JSONWebKey, error) {
	client, err := httpClientFor(f)
	if err != nil {
		return nil, err
	}
	defer client.CloseIdleConnections()
	discoveryURL := f.DiscoveryURL
	if discoveryURL == "" {
		discoveryURL = strings.TrimSuffix(f.Issuer, "/") + "/.well-known/openid-configuration"
	}
	raw, err := fetchBounded(ctx, client, discoveryURL)
	if err != nil {
		return nil, fmt.Errorf("fetching discovery document: %w", err)
	}
	var document discoveryDocument
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil, fmt.Errorf("invalid discovery document: %w", err)
	}
	if document.Issuer != f.Issuer {
		return nil, fmt.Errorf("discovery issuer does not match configured issuer")
	}
	if document.JWKSURI == "" {
		return nil, fmt.Errorf("discovery document has no jwks_uri")
	}
	rawKeys, err := fetchBounded(ctx, client, document.JWKSURI)
	if err != nil {
		return nil, fmt.Errorf("fetching JWKS: %w", err)
	}
	var set jose.JSONWebKeySet
	if err := json.Unmarshal(rawKeys, &set); err != nil {
		return nil, fmt.Errorf("invalid JWKS: %w", err)
	}
	return validateKeys(set, document.IDTokenSigningAlgValuesSupported)
}

// validateKeys selects supported public signing keys and rejects ambiguous IDs.
func validateKeys(set jose.JSONWebKeySet, advertised []string) (map[string]jose.JSONWebKey, error) {
	allowed := allowedAlgorithmNames
	if len(advertised) > 0 {
		allowed = intersectAlgorithms(allowedAlgorithmNames, advertised)
	}
	result := make(map[string]jose.JSONWebKey, len(set.Keys))
	for _, key := range set.Keys {
		if key.KeyID == "" {
			return nil, fmt.Errorf("a JWK without a kid cannot be selected")
		}
		if _, duplicate := result[key.KeyID]; duplicate {
			return nil, fmt.Errorf("duplicate kid %q in JWKS", key.KeyID)
		}
		if !key.IsPublic() {
			return nil, fmt.Errorf("JWKS key %q is not a public key", key.KeyID)
		}
		if key.Use != "" && key.Use != "sig" {
			continue
		}
		switch public := key.Key.(type) {
		case *rsa.PublicKey:
			if public.N.BitLen() < 2048 {
				return nil, fmt.Errorf("RSA key %q is below 2048 bits", key.KeyID)
			}
			if !slices.Contains(allowed, "RS256") {
				continue
			}
		case *ecdsa.PublicKey:
			if public.Curve != elliptic.P256() {
				return nil, fmt.Errorf("EC key %q must use curve P-256 for ES256", key.KeyID)
			}
			if !slices.Contains(allowed, "ES256") {
				continue
			}
		case ed25519.PublicKey:
			if !slices.Contains(allowed, "EdDSA") {
				continue
			}
		default:
			// A key type this verifier does not select for (e.g. an
			// encryption-only or unsupported key type present in the set).
			continue
		}
		result[key.KeyID] = key
	}
	return result, nil
}

func intersectAlgorithms(fixed, advertised []string) []string {
	result := make([]string, 0, len(fixed))
	for _, algorithm := range fixed {
		if slices.Contains(advertised, algorithm) {
			result = append(result, algorithm)
		}
	}
	return result
}
