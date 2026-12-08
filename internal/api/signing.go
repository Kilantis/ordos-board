package api

import (
	"context"
	"net/http"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/configuration"
	"github.com/danielgtaylor/huma/v2"
)

type signingOutput struct{ Body configuration.Signing }
type rotateSigningInput struct {
	Body struct {
		Account string `json:"account" minLength:"1" maxLength:"200" doc:"The account this key signs as, used as the JWT subject."`
	}
}

// mountSigning manages the outgoing signing key. Retired keys remain public
// for the token validity window; see docs/security.md.
func (s *Server) mountSigning(group huma.API) {
	mount(group, access.SigningKeyGet, huma.Operation{
		OperationID: "get-signing-key", Method: http.MethodGet, Path: "/signingKey",
		Summary: "Read the active outgoing public key",
	}, func(ctx context.Context, _ *struct{}) (*signingOutput, error) {
		if s.options.SigningKeys == nil {
			return &signingOutput{Body: s.options.Signing}, nil
		}
		public, err := s.options.SigningKeys.Public(ctx)
		if err != nil {
			return nil, s.apiError(ctx, "read outgoing key", err)
		}
		return &signingOutput{Body: public}, nil
	})
	mount(group, access.SigningKeyRotate, huma.Operation{
		OperationID: "rotate-signing-key", Method: http.MethodPost, Path: "/signingKey:rotate",
		Summary: "Generate a new outgoing key and activate it", MaxBodyBytes: 4096,
		Description: "Generates a replacement key and activates it immediately. The previous key keeps publishing in the JWKS for its retention window, so in-flight tokens it signed remain verifiable.",
	}, func(ctx context.Context, in *rotateSigningInput) (*signingOutput, error) {
		if s.options.SigningKeys == nil {
			return nil, NewError(Conflict, "outgoing key storage is unavailable")
		}
		public, err := s.options.SigningKeys.Rotate(ctx, in.Body.Account, s.options.Now())
		if err != nil {
			return nil, s.apiError(ctx, "rotate outgoing key", err)
		}
		caller, _ := CallerOf(ctx)
		s.options.Log.InfoContext(ctx, "outgoing signing key rotated", "account", caller.ID, "key", public.KeyID)
		return &signingOutput{Body: public}, nil
	})
}
