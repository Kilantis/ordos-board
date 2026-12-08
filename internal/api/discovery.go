package api

import (
	"context"
	"crypto/ed25519"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-jose/go-jose/v4"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/configuration"
)

// discoveryDocument is the OpenID metadata a receiver reads to find the keys.
type discoveryDocument struct {
	Issuer            string   `json:"issuer" doc:"This board's public origin, which its federation tokens name as their issuer."`
	JWKSURI           string   `json:"jwks_uri" doc:"Where the keys that verify those tokens are published."`
	SigningAlgorithms []string `json:"id_token_signing_alg_values_supported"`
	ResponseTypes     []string `json:"response_types_supported"`
	SubjectTypes      []string `json:"subject_types_supported"`
}

type discoveryOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         discoveryDocument
}

// mountDiscovery registers the board's own discovery document and signing keys.
func (s *Server) mountDiscovery(group huma.API) {
	mountOpen(group, huma.Operation{
		OperationID: "read-openid-configuration", Method: http.MethodGet,
		Path: "/.well-known/openid-configuration", Summary: "Read this board's OpenID discovery document",
		Description: "Public, no authentication: a server that receives a federation-authenticated call from this board reads it to find the keys that verify the token.",
	}, func(ctx context.Context, _ *struct{}) (*discoveryOutput, error) {
		return &discoveryOutput{CacheControl: "public, max-age=300", Body: discoveryDocument{
			Issuer:            s.options.APIURL,
			JWKSURI:           s.options.APIURL + "/.well-known/jwks.json",
			SigningAlgorithms: []string{"EdDSA"},
			ResponseTypes:     []string{"id_token"},
			SubjectTypes:      []string{"public"},
		}}, nil
	})

	mountOpen(group, huma.Operation{
		OperationID: "read-outgoing-jwks", Method: http.MethodGet,
		Path: "/.well-known/jwks.json", Summary: "Read the keys this board's own tokens are signed with",
		Description: "Public, no authentication. The set holds the active outgoing key, any prepared replacements, and keys retired in the last six minutes. Receivers refresh on an unknown key ID after rotation; retained keys verify tokens signed just before it.",
	}, func(ctx context.Context, _ *struct{}) (*jwksOutput, error) {
		published, err := s.publishedKeys(ctx, s.options.Now())
		if err != nil {
			return nil, s.apiError(ctx, "read the outgoing keys", err)
		}
		keys := []jose.JSONWebKey{}
		for _, key := range published {
			public, err := access.ParseServicePublicKey(key.PublicKey)
			if err != nil {
				return nil, s.apiError(ctx, "read the outgoing keys", err)
			}
			keys = append(keys, jose.JSONWebKey{
				Key: ed25519.PublicKey(public), KeyID: key.KeyID, Use: "sig", Algorithm: "EdDSA",
			})
		}
		return &jwksOutput{CacheControl: "public, max-age=60", Body: jose.JSONWebKeySet{Keys: keys}}, nil
	})
}

// publishedKeys reads the outgoing keys to publish, falling back to the single
// configured one when the board keeps no key store.
func (s *Server) publishedKeys(ctx context.Context, now time.Time) ([]configuration.Signing, error) {
	if s.options.SigningKeys != nil {
		return s.options.SigningKeys.Published(ctx, now)
	}
	if s.options.Signing.PublicKey == "" {
		return nil, nil
	}
	return []configuration.Signing{s.options.Signing}, nil
}
