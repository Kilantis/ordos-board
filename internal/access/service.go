package access

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"strings"
	"time"
)

// Service accounts exchange signed Ed25519 assertions for access tokens.

// ServiceKey is a registered public key. An account can hold several so a
// caller can be moved to a new key before the old one is revoked.
type ServiceKey struct {
	ID        string    `json:"id"`
	PublicKey string    `json:"publicKey"`
	Created   time.Time `json:"created"`
}

// ServiceCredentials contains the account and private key used to sign assertions.
type ServiceCredentials struct {
	Account    string `json:"account"`
	KeyID      string `json:"keyID"`
	PrivateKey string `json:"privateKey"`
}

// GenerateServiceCredentials creates a key pair, returning the private material
// for the caller to download and the public key for the server to store.
func GenerateServiceCredentials(account, keyID string) (ServiceCredentials, string, error) {
	if account == "" || keyID == "" {
		return ServiceCredentials{}, "", fmt.Errorf("%w: account and key id are required", ErrInvalidIdentity)
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return ServiceCredentials{}, "", err
	}
	privateDER, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return ServiceCredentials{}, "", err
	}
	publicPEM, err := EncodeServicePublicKey(public)
	if err != nil {
		return ServiceCredentials{}, "", err
	}
	credentials := ServiceCredentials{
		Account:    account,
		KeyID:      keyID,
		PrivateKey: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateDER})),
	}
	return credentials, publicPEM, nil
}

// EncodeServicePublicKey writes a public key as one PEM block.
func EncodeServicePublicKey(key ed25519.PublicKey) (string, error) {
	if len(key) != ed25519.PublicKeySize {
		return "", fmt.Errorf("%w: public key must use Ed25519", ErrInvalidIdentity)
	}
	encoded, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: encoded})), nil
}

// ParseServicePublicKey reads exactly one Ed25519 public key PEM block.
func ParseServicePublicKey(encoded string) (ed25519.PublicKey, error) {
	block, rest := pem.Decode([]byte(encoded))
	if block == nil || block.Type != "PUBLIC KEY" || len(bytes.TrimSpace(rest)) != 0 {
		return nil, fmt.Errorf("%w: public key must be one Ed25519 PUBLIC KEY PEM block", ErrInvalidIdentity)
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid public key", ErrInvalidIdentity)
	}
	key, ok := parsed.(ed25519.PublicKey)
	if !ok {
		return nil, fmt.Errorf("%w: public key must use Ed25519", ErrInvalidIdentity)
	}
	return key, nil
}

// ServiceAssertion is what a service account signs to obtain a token. Audience
// addresses one server, ID makes the assertion single-use, and the short window
// between IssuedAt and ExpiresAt bounds how long a captured one is worth having.
type ServiceAssertion struct {
	Subject   string `json:"sub"`
	Audience  string `json:"aud"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
	ID        string `json:"jti"`
}

// serviceHeader selects the key that signed an assertion. The algorithm is
// checked against the one algorithm this server accepts, never chosen by it.
type serviceHeader struct {
	Algorithm string `json:"alg"`
	Type      string `json:"typ"`
	KeyID     string `json:"kid"`
}

// assertionEncoding is unpadded base64url, decoded strictly so one signature
// cannot be spelled two ways.
var assertionEncoding = base64.RawURLEncoding.Strict()

// assertionLifetime limits a signed assertion’s validity to one minute.
const assertionLifetime = time.Minute

// maxAssertionBytes bounds the work an unauthenticated request can ask for.
const maxAssertionBytes = 8192

// clockSkew tolerates a caller whose clock differs from the server's.
const clockSkew = 30 * time.Second

// Assertion signs a single token exchange addressed to one audience.
func (c ServiceCredentials) Assertion(audience string, now time.Time) (string, error) {
	if c.Account == "" || c.KeyID == "" || audience == "" {
		return "", fmt.Errorf("%w: account, key id and audience are required", ErrInvalidIdentity)
	}
	unique := make([]byte, 32)
	rand.Read(unique)
	return c.SignedJWT(ServiceAssertion{
		Subject:   c.Account,
		Audience:  audience,
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(assertionLifetime).Unix(),
		ID:        assertionEncoding.EncodeToString(unique),
	})
}

// SignedJWT signs claims with these Ed25519 credentials.
func (c ServiceCredentials) SignedJWT(claims any) (string, error) {
	if c.KeyID == "" {
		return "", fmt.Errorf("%w: key id is required", ErrInvalidIdentity)
	}
	key, err := parsePrivateKey(c.PrivateKey)
	if err != nil {
		return "", err
	}
	header, err := json.Marshal(serviceHeader{Algorithm: "EdDSA", Type: "JWT", KeyID: c.KeyID})
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signed := assertionEncoding.EncodeToString(header) + "." + assertionEncoding.EncodeToString(body)
	return signed + "." + assertionEncoding.EncodeToString(ed25519.Sign(key, []byte(signed))), nil
}

// ReadServiceAssertion extracts the account and key the assertion claims to
// come from, so the server can look up the key that must verify it. Nothing it
// returns is trusted until VerifyServiceAssertion succeeds.
func ReadServiceAssertion(assertion string) (ServiceAssertion, string, error) {
	if assertion == "" || len(assertion) > maxAssertionBytes {
		return ServiceAssertion{}, "", ErrCredentials
	}
	header, claims, _, ok := cutAssertion(assertion)
	var declared serviceHeader
	var written ServiceAssertion
	if !ok || decodeAssertion(header, &declared) != nil || decodeAssertion(claims, &written) != nil {
		return ServiceAssertion{}, "", ErrCredentials
	}
	if declared.Algorithm != "EdDSA" || declared.Type != "JWT" || declared.KeyID == "" {
		return ServiceAssertion{}, "", ErrCredentials
	}
	return written, declared.KeyID, nil
}

// VerifyServiceAssertion checks the signature, audience and validity period.
// The caller must also reject previously used assertion IDs.
func VerifyServiceAssertion(assertion, audience string, key ed25519.PublicKey, now time.Time) (ServiceAssertion, error) {
	if len(key) != ed25519.PublicKeySize || audience == "" {
		return ServiceAssertion{}, ErrCredentials
	}
	claims, _, err := ReadServiceAssertion(assertion)
	if err != nil {
		return ServiceAssertion{}, err
	}
	header, body, signature, _ := cutAssertion(assertion)
	signed, err := assertionEncoding.DecodeString(signature)
	if err != nil || !ed25519.Verify(key, []byte(header+"."+body), signed) {
		return ServiceAssertion{}, ErrCredentials
	}
	switch {
	case claims.Subject == "" || claims.ID == "" || len(claims.ID) > 128,
		claims.Audience != audience,
		claims.ExpiresAt <= now.Unix(),
		claims.ExpiresAt <= claims.IssuedAt,
		claims.ExpiresAt > claims.IssuedAt+int64(assertionLifetime.Seconds()),
		claims.IssuedAt > now.Add(clockSkew).Unix(),
		claims.IssuedAt < now.Add(-assertionLifetime-clockSkew).Unix():
		return ServiceAssertion{}, ErrCredentials
	}
	return claims, nil
}

// cutAssertion splits an assertion into its three parts and reports whether it
// had exactly three.
func cutAssertion(assertion string) (header, claims, signature string, ok bool) {
	header, rest, ok := strings.Cut(assertion, ".")
	if !ok {
		return "", "", "", false
	}
	claims, signature, ok = strings.Cut(rest, ".")
	if !ok || strings.Contains(signature, ".") {
		return "", "", "", false
	}
	return header, claims, signature, true
}

// decodeAssertion decodes one part and refuses unknown or repeated fields:
// claims that two readers could interpret differently are not credentials.
func decodeAssertion(part string, into any) error {
	raw, err := assertionEncoding.DecodeString(part)
	if err != nil {
		return ErrCredentials
	}
	reader := json.NewDecoder(bytes.NewReader(raw))
	reader.DisallowUnknownFields()
	if err := reader.Decode(into); err != nil {
		return ErrCredentials
	}
	if err := reader.Decode(new(any)); err != io.EOF {
		return ErrCredentials
	}
	// encoding/json keeps the last of two fields with the same name. Another
	// reader could keep the first and disagree about the audience or the
	// assertion's identity, so a repeated field is not a credential.
	return rejectDuplicateFields(json.NewDecoder(bytes.NewReader(raw)))
}

// rejectDuplicateFields reads one JSON value and refuses an object that names a
// field twice. Typed decoding has already bounded the value's shape and depth.
func rejectDuplicateFields(reader *json.Decoder) error {
	token, err := reader.Token()
	if err != nil {
		return ErrCredentials
	}
	opening, nested := token.(json.Delim)
	if !nested {
		return nil
	}
	seen := map[string]struct{}{}
	for reader.More() {
		if opening == '{' {
			name, err := reader.Token()
			if err != nil {
				return ErrCredentials
			}
			field, named := name.(string)
			if !named {
				return ErrCredentials
			}
			if _, repeated := seen[field]; repeated {
				return ErrCredentials
			}
			seen[field] = struct{}{}
		}
		if err := rejectDuplicateFields(reader); err != nil {
			return err
		}
	}
	if _, err := reader.Token(); err != nil {
		return ErrCredentials
	}
	return nil
}

// PublicKeyOf returns the public half of a private credential, so a board can
// report which key it signs with without ever reporting the key itself.
func PublicKeyOf(credentials ServiceCredentials) (string, error) {
	key, err := parsePrivateKey(credentials.PrivateKey)
	if err != nil {
		return "", err
	}
	return EncodeServicePublicKey(key.Public().(ed25519.PublicKey))
}

func parsePrivateKey(encoded string) (ed25519.PrivateKey, error) {
	block, rest := pem.Decode([]byte(encoded))
	if block == nil || block.Type != "PRIVATE KEY" || len(bytes.TrimSpace(rest)) != 0 {
		return nil, fmt.Errorf("%w: private key must be one PRIVATE KEY PEM block", ErrInvalidIdentity)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid private key", ErrInvalidIdentity)
	}
	key, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("%w: private key must use Ed25519", ErrInvalidIdentity)
	}
	return key, nil
}
