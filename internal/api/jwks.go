package api

import (
	"context"
	"crypto/ed25519"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-jose/go-jose/v4"

	"code.kilantis.com/ordos-board/internal/access"
)

type jwksInput struct {
	Account string `path:"account"`
}

type jwksOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         jose.JSONWebKeySet
}

// mountJWKS registers a service account's public keys as a standard JWK Set,
// built from the same stored public keys GET .../keys already reports in
// PEM. Public, no authentication: a federation consumer fetches this before
// it has any credential of its own.
func (s *Server) mountJWKS(group huma.API) {
	mountOpen(group, huma.Operation{
		OperationID: "read-service-account-jwks", Method: http.MethodGet,
		Path: "/iam/serviceAccounts/{account}/jwks.json", Summary: "Read a service account's public keys as a JWK Set",
	}, func(ctx context.Context, in *jwksInput) (*jwksOutput, error) {
		var keys []jose.JSONWebKey
		after := ""
		for {
			page, err := s.options.Accounts.ListKeys(ctx, in.Account, after, 200)
			if err != nil {
				return nil, s.apiError(ctx, "read the keys", err)
			}
			for _, key := range page {
				public, err := access.ParseServicePublicKey(key.PublicKey)
				if err != nil {
					return nil, s.apiError(ctx, "read the keys", err)
				}
				keys = append(keys, jose.JSONWebKey{
					Key: ed25519.PublicKey(public), KeyID: key.ID, Use: "sig", Algorithm: "EdDSA",
				})
			}
			if len(page) < 200 {
				break
			}
			after = page[len(page)-1].ID
		}
		if keys == nil {
			keys = []jose.JSONWebKey{}
		}
		return &jwksOutput{CacheControl: "public, max-age=60", Body: jose.JSONWebKeySet{Keys: keys}}, nil
	})
}
