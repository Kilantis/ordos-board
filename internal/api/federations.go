package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/access/store"
)

// FederationBody contains the public configuration of a trusted issuer.
type FederationBody struct {
	ID           string             `json:"id"`
	Name         string             `json:"name,omitempty" doc:"Optional display name; the interface shows id when absent."`
	Issuer       string             `json:"issuer"`
	DiscoveryURL *string            `json:"discoveryURL"`
	Audiences    []string           `json:"audiences"`
	CABundle     *string            `json:"caBundle"`
	Attributes   []access.Attribute `json:"attributes"`
	Subject      access.Subject     `json:"subject"`
	Enabled      bool               `json:"enabled"`
	Created      string             `json:"created"`
	Updated      string             `json:"updated"`
}

func federationBody(f store.FederationInfo) FederationBody {
	body := FederationBody{
		ID: f.ID, Name: f.Name, Issuer: f.Issuer, Audiences: f.Audiences,
		Attributes: f.Attributes.Attributes, Subject: f.Attributes.Subject,
		Enabled: f.Enabled, Created: moment(f.Created), Updated: moment(f.Updated),
	}
	if body.Attributes == nil {
		body.Attributes = []access.Attribute{}
	}
	if body.Audiences == nil {
		body.Audiences = []string{}
	}
	if f.DiscoveryURL != "" {
		body.DiscoveryURL = &f.DiscoveryURL
	}
	if f.CABundle != "" {
		body.CABundle = &f.CABundle
	}
	return body
}

type federationBodyInput struct {
	ID           string             `json:"id" minLength:"1" maxLength:"200"`
	Name         string             `json:"name,omitempty" maxLength:"200"`
	Issuer       string             `json:"issuer" minLength:"1" maxLength:"2000"`
	DiscoveryURL string             `json:"discoveryURL,omitempty" maxLength:"2000"`
	Audiences    []string           `json:"audiences"`
	CABundle     string             `json:"caBundle,omitempty" maxLength:"65536"`
	Attributes   []access.Attribute `json:"attributes,omitempty"`
	Subject      access.Subject     `json:"subject"`
	Enabled      *bool              `json:"enabled,omitempty"`
}

type createFederationInput struct{ Body federationBodyInput }

type updateFederationInput struct {
	ID      string `path:"id"`
	IfMatch string `header:"If-Match" doc:"The ETag of the federation being replaced."`
	Body    federationBodyInput
}

type federationIDInput struct {
	ID string `path:"id"`
}

type listFederationsInput struct {
	Name  string `query:"name" maxLength:"200" doc:"Literal case-insensitive match on ID or display name"`
	After string `query:"after"`
	Limit int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
}

type federationOutput struct {
	ETag string `header:"ETag"`
	Body FederationBody
}
type federationsOutput struct {
	Body struct {
		Items []FederationBody `json:"items"`
		Next  string           `json:"next,omitempty"`
	}
}

func (in federationBodyInput) info() store.FederationInfo {
	enabled := in.Enabled == nil || *in.Enabled
	return store.FederationInfo{
		ID: in.ID, Name: in.Name, Issuer: in.Issuer, DiscoveryURL: in.DiscoveryURL,
		Audiences: in.Audiences, CABundle: in.CABundle,
		Attributes: access.AttributeMapping{Attributes: in.Attributes, Subject: in.Subject},
		Enabled:    enabled,
	}
}

// mountFederations registers incoming federation configuration. Grants are
// managed through /iam/bindings (bindings.go), not a nested route here.
func (s *Server) mountFederations(group huma.API) {
	mount(group, access.FederationsList, huma.Operation{
		OperationID: "list-federations", Method: http.MethodGet, Path: "/federations",
		Summary: "List trusted external token issuers",
	}, func(ctx context.Context, in *listFederationsInput) (*federationsOutput, error) {
		found, err := s.options.Accounts.ListFederations(ctx, in.Name, in.After, in.Limit)
		if err != nil {
			return nil, s.apiError(ctx, "list the federations", err)
		}
		answer := &federationsOutput{}
		answer.Body.Items = make([]FederationBody, 0, len(found))
		for _, f := range found {
			answer.Body.Items = append(answer.Body.Items, federationBody(f))
		}
		if len(found) == in.Limit {
			answer.Body.Next = found[len(found)-1].ID
		}
		return answer, nil
	})

	mount(group, access.FederationsCreate, huma.Operation{
		OperationID: "create-federation", Method: http.MethodPost, Path: "/federations",
		Summary: "Trust a new external token issuer", DefaultStatus: http.StatusCreated, MaxBodyBytes: 1 << 16,
	}, func(ctx context.Context, in *createFederationInput) (*federationOutput, error) {
		info := in.Body.info()
		if err := s.options.Accounts.CreateFederation(ctx, info, s.options.Now()); err != nil {
			return nil, s.apiError(ctx, "create the federation", err)
		}
		// Drop any cached discovery/JWKS immediately: the change must take
		// effect on the very next request, not survive until the TTL expires.
		s.federation.Invalidate(info.ID)
		saved, err := s.options.Accounts.GetFederation(ctx, info.ID)
		if err != nil {
			return nil, s.apiError(ctx, "create the federation", err)
		}
		return &federationOutput{ETag: saved.ETag, Body: federationBody(saved)}, nil
	})

	mount(group, access.FederationsGet, huma.Operation{
		OperationID: "get-federation", Method: http.MethodGet, Path: "/federations/{id}",
		Summary: "Read one federation",
	}, func(ctx context.Context, in *federationIDInput) (*federationOutput, error) {
		found, err := s.options.Accounts.GetFederation(ctx, in.ID)
		if err != nil {
			return nil, s.apiError(ctx, "read the federation", err)
		}
		return &federationOutput{ETag: found.ETag, Body: federationBody(found)}, nil
	})

	mount(group, access.FederationsUpdate, huma.Operation{
		OperationID: "update-federation", Method: http.MethodPut, Path: "/federations/{id}",
		Summary: "Replace a federation's configuration", MaxBodyBytes: 1 << 16,
		Description: "Omit enabled to keep the current activation state. Requires If-Match with the ETag from GET: 428 without it, 412 if the federation changed since. 409, naming the offending grants, if the new attributes would orphan an attribute an existing grant requires. Any change invalidates the cached discovery/JWKS for this federation.",
	}, func(ctx context.Context, in *updateFederationInput) (*federationOutput, error) {
		caller, _ := CallerOf(ctx)
		if in.Body.ID != in.ID {
			return nil, NewError(InvalidArgument, "the federation id must match the request path")
		}
		info := in.Body.info()
		if in.Body.Enabled == nil {
			// UpdateFederation checks If-Match again inside the write transaction.
			current, err := s.options.Accounts.GetFederation(ctx, in.ID)
			if err != nil {
				return nil, s.apiError(ctx, "read the federation", err)
			}
			info.Enabled = current.Enabled
		}
		if err := s.options.Accounts.UpdateFederation(ctx, info, in.IfMatch, s.options.Now(), caller.Permissions); err != nil {
			return nil, s.apiError(ctx, "update the federation", err)
		}
		s.federation.Invalidate(info.ID)
		saved, err := s.options.Accounts.GetFederation(ctx, info.ID)
		if err != nil {
			return nil, s.apiError(ctx, "update the federation", err)
		}
		return &federationOutput{ETag: saved.ETag, Body: federationBody(saved)}, nil
	})

	mount(group, access.FederationsDelete, huma.Operation{
		OperationID: "delete-federation", Method: http.MethodDelete, Path: "/federations/{id}",
		Summary: "Delete a federation", DefaultStatus: http.StatusNoContent,
		Description: "Cascades: every grant under this federation is deleted with it.",
	}, func(ctx context.Context, in *federationIDInput) (*struct{}, error) {
		err := s.options.Accounts.DeleteFederation(ctx, in.ID)
		s.federation.Invalidate(in.ID)
		return nil, s.apiError(ctx, "delete the federation", err)
	})
}
