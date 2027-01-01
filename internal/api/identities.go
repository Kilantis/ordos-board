package api

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"code.kilantis.com/ordos-board/internal/access"
)

// Users and service accounts share handlers but require separate permissions.
// Role assignments are managed through /iam/bindings.

type accountsInput struct {
	Name  string `query:"name" doc:"Case-insensitive substring match on the id or the display name."`
	After string `query:"after" doc:"The last identifier of the previous page."`
	Limit int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
}

type accountInput struct {
	Account string `path:"account"`
}

type createAccountInput struct {
	Account string `path:"account"`
	Body    struct {
		Name string `json:"name,omitempty" maxLength:"200"`
		// A person needs a password to sign in with. A service account must not
		// have one: it authenticates with a key it signs with.
		Password string `json:"password,omitempty" maxLength:"72"`
		Enabled  *bool  `json:"enabled,omitempty" doc:"Whether the account may authenticate. New accounts are enabled."`
	}
}

type patchAccountInput struct {
	Account string `path:"account"`
	Body    struct {
		Name    *string `json:"name,omitempty" doc:"Omit to leave the name unchanged."`
		Enabled *bool   `json:"enabled,omitempty" doc:"Omit to leave enabled state unchanged. false explicitly disables the account and revokes its sessions."`
	}
}

type resetPasswordInput struct {
	Account string `path:"account"`
	Body    struct {
		Password string `json:"password" minLength:"1" maxLength:"72"`
	}
}

type accountOutput struct{ Body Account }

type accountsOutput struct {
	Body struct {
		Items []Account `json:"items"`
		Next  string    `json:"next,omitempty" doc:"The cursor for the next page, absent on the last."`
	}
}

type keysInput struct {
	Account string `path:"account"`
	After   string `query:"after"`
	Limit   int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
}

type keyInput struct {
	Account string `path:"account"`
	Key     string `path:"key"`
}

type addKeyInput struct {
	Account string `path:"account"`
	Body    struct {
		Mode      string `json:"mode" enum:"register,generate" doc:"register requires publicKey; generate rejects it and returns the generated private key once."`
		ID        string `json:"id" minLength:"1" maxLength:"120" doc:"Key ID used in signed assertions."`
		PublicKey string `json:"publicKey,omitempty" maxLength:"4096" doc:"An Ed25519 public key in PEM. Required with mode=register; rejected with mode=generate."`
	}
}

type keyOutput struct{ Body access.ServiceKey }

// AddedKey includes credentials when a key pair was generated.
// The private key is returned once and is not stored.
type AddedKey struct {
	access.ServiceKey
	Credentials *access.ServiceCredentials `json:"credentials,omitempty" doc:"Generated credentials, returned once when mode=generate."`
}

type addedKeyOutput struct {
	CacheControl string `header:"Cache-Control"`
	Location     string `header:"Location"`
	Body         AddedKey
}

type keysOutput struct {
	Body struct {
		Items []access.ServiceKey `json:"items"`
		Next  string              `json:"next,omitempty"`
	}
}

type sessionsInput struct {
	Account string `path:"account"`
	After   string `query:"after"`
	Limit   int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
}

type revokeSessionInput struct {
	Account string `path:"account"`
	Session string `path:"session"`
}

type sessionsOutput struct {
	Body struct {
		Items []access.Session `json:"items"`
		Next  string           `json:"next,omitempty"`
	}
}

// mountIdentities registers the accounts, their keys and their sessions under
// /iam/users and /iam/serviceAccounts.
func (s *Server) mountIdentities(group huma.API) {
	for _, resource := range []struct {
		kind                                             access.Kind
		path, name                                       string
		list, get, create, update, resetPassword, remove access.Permission
		hasPassword                                      bool
	}{
		{access.OfUser, "/iam/users", "user",
			access.IAMUsersList, access.IAMUsersGet, access.IAMUsersCreate, access.IAMUsersUpdate,
			access.IAMUsersResetPassword, access.IAMUsersDelete, true},
		{access.OfService, "/iam/serviceAccounts", "service account",
			access.IAMServiceAccountsList, access.IAMServiceAccountsGet, access.IAMServiceAccountsCreate,
			access.IAMServiceAccountsUpdate, "", access.IAMServiceAccountsDelete, false},
	} {
		mount(group, resource.list, huma.Operation{
			OperationID: "list-" + slug(resource.name) + "s", Method: http.MethodGet, Path: resource.path,
			Summary: "List " + resource.name + "s",
		}, func(ctx context.Context, in *accountsInput) (*accountsOutput, error) {
			found, err := s.options.Accounts.ListIdentities(ctx, resource.kind, in.Name, in.After, in.Limit)
			if err != nil {
				return nil, s.apiError(ctx, "list the accounts", err)
			}
			answer := &accountsOutput{}
			answer.Body.Items = []Account{}
			for _, identity := range found {
				answer.Body.Items = append(answer.Body.Items, accountOf(identity))
			}
			if len(found) == in.Limit {
				answer.Body.Next = found[len(found)-1].ID
			}
			return answer, nil
		})

		mount(group, resource.get, huma.Operation{
			OperationID: "get-" + slug(resource.name), Method: http.MethodGet, Path: resource.path + "/{account}",
			Summary: "Read one " + resource.name,
		}, func(ctx context.Context, in *accountInput) (*accountOutput, error) {
			identity, err := s.options.Accounts.GetIdentity(ctx, in.Account, resource.kind)
			if err != nil {
				return nil, s.apiError(ctx, "read the account", err)
			}
			return &accountOutput{Body: accountOf(identity)}, nil
		})

		mount(group, resource.create, huma.Operation{
			OperationID: "create-" + slug(resource.name), Method: http.MethodPost, Path: resource.path + "/{account}",
			Summary: "Create a " + resource.name + " without role assignments", DefaultStatus: http.StatusCreated, MaxBodyBytes: 8192,
			Description: "Roles are assigned separately, through /iam/bindings.",
		}, func(ctx context.Context, in *createAccountInput) (*accountOutput, error) {
			identity := access.Identity{
				ID: in.Account, Kind: resource.kind, Roles: []access.Role{},
				Name: in.Body.Name, Enabled: in.Body.Enabled == nil || *in.Body.Enabled,
			}
			if err := s.options.Accounts.CreateIdentity(ctx, identity, in.Body.Password, s.options.Now()); err != nil {
				return nil, s.apiError(ctx, "create the account", err)
			}
			return &accountOutput{Body: accountOf(identity)}, nil
		})

		mount(group, resource.update, huma.Operation{
			OperationID: "update-" + slug(resource.name), Method: http.MethodPatch, Path: resource.path + "/{account}",
			Summary: "Change a " + resource.name + "'s name or enabled state", MaxBodyBytes: 4096,
			Description: "Omitted fields stay unchanged. Disabling revokes every session the account holds; renaming does not. Roles are not editable here.",
		}, func(ctx context.Context, in *patchAccountInput) (*accountOutput, error) {
			identity, err := s.options.Accounts.PatchIdentity(ctx, in.Account, resource.kind, in.Body.Name, in.Body.Enabled, s.options.Now())
			if err != nil {
				return nil, s.apiError(ctx, "update the account", err)
			}
			return &accountOutput{Body: accountOf(identity)}, nil
		})

		if resource.hasPassword {
			mount(group, resource.resetPassword, huma.Operation{
				OperationID: "reset-" + slug(resource.name) + "-password", Method: http.MethodPost,
				Path:    resource.path + "/{account}:resetPassword",
				Summary: "Reset a " + resource.name + "'s password", DefaultStatus: http.StatusNoContent, MaxBodyBytes: 4096,
				Description: "Accepts a new password without the current one. Revokes every credential the account holds.",
			}, func(ctx context.Context, in *resetPasswordInput) (*struct{}, error) {
				return nil, s.apiError(ctx, "reset the password",
					s.options.Accounts.ResetPassword(ctx, in.Account, in.Body.Password, s.options.Now()))
			})
		}

		mount(group, resource.remove, huma.Operation{
			OperationID: "delete-" + slug(resource.name), Method: http.MethodDelete, Path: resource.path + "/{account}",
			Summary: "Delete a " + resource.name, DefaultStatus: http.StatusNoContent,
		}, func(ctx context.Context, in *accountInput) (*struct{}, error) {
			return nil, s.apiError(ctx, "delete the account",
				s.options.Accounts.DeleteIdentity(ctx, in.Account, resource.kind))
		})
	}

	mount(group, access.IAMUsersSessionsList, huma.Operation{
		OperationID: "list-user-sessions", Method: http.MethodGet, Path: "/iam/users/{account}/sessions",
		Summary: "List an account's sessions",
	}, func(ctx context.Context, in *sessionsInput) (*sessionsOutput, error) {
		if _, err := s.options.Accounts.GetIdentity(ctx, in.Account, access.OfUser); err != nil {
			return nil, s.apiError(ctx, "read the user", err)
		}
		found, err := s.options.Accounts.ListSessions(ctx, in.Account, in.After, in.Limit, s.options.Now())
		if err != nil {
			return nil, s.apiError(ctx, "list the sessions", err)
		}
		answer := &sessionsOutput{}
		answer.Body.Items = found
		if len(found) == in.Limit {
			answer.Body.Next = found[len(found)-1].ID
		}
		return answer, nil
	})

	mount(group, access.IAMUsersSessionsRevoke, huma.Operation{
		OperationID: "revoke-user-session", Method: http.MethodDelete, Path: "/iam/users/{account}/sessions/{session}",
		Summary: "Revoke one session", DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *revokeSessionInput) (*struct{}, error) {
		if _, err := s.options.Accounts.GetIdentity(ctx, in.Account, access.OfUser); err != nil {
			return nil, s.apiError(ctx, "read the user", err)
		}
		return nil, s.apiError(ctx, "revoke the session",
			s.options.Accounts.RevokeSession(ctx, in.Session, in.Account))
	})

	s.mountKeys(group)
}

// mountKeys registers a service account's public keys. A key is created and
// revoked, never updated: replacing a key's material in place would be a
// silent change of credential.
func (s *Server) mountKeys(group huma.API) {
	mount(group, access.IAMServiceAccountsGet, huma.Operation{
		OperationID: "list-service-account-keys", Method: http.MethodGet,
		Path: "/iam/serviceAccounts/{account}/keys", Summary: "List a service account's public keys",
	}, func(ctx context.Context, in *keysInput) (*keysOutput, error) {
		if _, err := s.options.Accounts.GetIdentity(ctx, in.Account, access.OfService); err != nil {
			return nil, s.apiError(ctx, "read the service account", err)
		}
		found, err := s.options.Accounts.ListKeys(ctx, in.Account, in.After, in.Limit)
		if err != nil {
			return nil, s.apiError(ctx, "list the keys", err)
		}
		answer := &keysOutput{}
		answer.Body.Items = found
		if len(found) == in.Limit {
			answer.Body.Next = found[len(found)-1].ID
		}
		return answer, nil
	})

	mount(group, access.IAMServiceAccountsGet, huma.Operation{
		OperationID: "get-service-account-key", Method: http.MethodGet,
		Path: "/iam/serviceAccounts/{account}/keys/{key}", Summary: "Read one public key",
	}, func(ctx context.Context, in *keyInput) (*keyOutput, error) {
		key, err := s.options.Accounts.GetKey(ctx, in.Account, in.Key)
		if err != nil {
			return nil, s.apiError(ctx, "read the key", err)
		}
		return &keyOutput{Body: key}, nil
	})

	mount(group, access.IAMServiceAccountsKeysCreate, huma.Operation{
		OperationID: "add-service-account-key", Method: http.MethodPost,
		Path: "/iam/serviceAccounts/{account}/keys", Summary: "Register or generate a public key",
		DefaultStatus: http.StatusCreated, MaxBodyBytes: 8192,
		Description: "mode=register stores publicKey. mode=generate creates a key pair and returns the private key once, with Cache-Control: no-store. The server stores only the public key.",
	}, func(ctx context.Context, in *addKeyInput) (*addedKeyOutput, error) {
		var public, private string
		switch in.Body.Mode {
		case "register":
			if in.Body.PublicKey == "" {
				return nil, NewError(InvalidArgument, "mode=register requires publicKey")
			}
			public = in.Body.PublicKey
		case "generate":
			if in.Body.PublicKey != "" {
				return nil, NewError(InvalidArgument, "mode=generate rejects publicKey")
			}
			credentials, generated, err := access.GenerateServiceCredentials(in.Account, in.Body.ID)
			if err != nil {
				return nil, s.apiError(ctx, "generate the credentials", err)
			}
			public, private = generated, credentials.PrivateKey
		default:
			return nil, NewError(InvalidArgument, "mode must be register or generate")
		}
		key, err := s.options.Accounts.AddKey(ctx, in.Account, in.Body.ID, public, s.options.Now())
		if err != nil {
			return nil, s.apiError(ctx, "register the key", err)
		}
		answer := &addedKeyOutput{Location: routes + "/iam/serviceAccounts/" + url.PathEscape(in.Account) + "/keys/" + url.PathEscape(key.ID)}
		answer.Body = AddedKey{ServiceKey: key}
		if private != "" {
			answer.CacheControl = "no-store"
			answer.Body.Credentials = &access.ServiceCredentials{Account: in.Account, KeyID: key.ID, PrivateKey: private}
		}
		return answer, nil
	})

	mount(group, access.IAMServiceAccountsKeysDelete, huma.Operation{
		OperationID: "delete-service-account-key", Method: http.MethodDelete,
		Path: "/iam/serviceAccounts/{account}/keys/{key}", Summary: "Revoke a public key",
		DefaultStatus: http.StatusNoContent,
		Description:   "Revoking a key also stops the access tokens that were issued through it.",
	}, func(ctx context.Context, in *keyInput) (*struct{}, error) {
		return nil, s.apiError(ctx, "revoke the key", s.options.Accounts.DeleteKey(ctx, in.Account, in.Key))
	})
}

func slug(name string) string { return strings.ReplaceAll(name, " ", "-") }
