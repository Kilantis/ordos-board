package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"code.kilantis.com/ordos-board/internal/access"
)

// Signing in is how a caller acquires permissions, so these routes declare
// none. Everything they do is bounded by who is asking: your own session, your
// own password, your own account.

// An Account is one account, as the interface shows it.
type Account struct {
	ID   string      `json:"id" doc:"The account's login."`
	Name string      `json:"name" doc:"The name shown beside what this account writes."`
	Kind access.Kind `json:"kind" doc:"person or program: user or service."`
	// Roles is the set of roles this account holds; it may be empty.
	Roles []access.Role `json:"roles" doc:"The roles this account holds. May be empty."`
	// Enabled says whether the account may authenticate. A disabled account
	// keeps its name on everything it wrote and can be enabled again.
	Enabled bool `json:"enabled"`
}

// A SessionBody is what a caller is told about the credential it now holds. The
// credential itself is in the cookie and never in the body.
type SessionBody struct {
	Account Account   `json:"account" doc:"The signed-in account."`
	Expires time.Time `json:"expires" doc:"When the session stops working unless it is renewed."`
	CSRF    string    `json:"csrf" doc:"The token that must accompany every change made with this session."`
	// Permissions is what this caller's role grants, so an interface can leave
	// out what it would only be refused. It is a convenience, not a decision:
	// every route checks the permission it declares whatever a caller believes
	// it holds.
	Permissions []access.Permission `json:"permissions"`
}

type signInInput struct {
	Origin string `header:"Origin"`
	Body   struct {
		Account  string `json:"account" minLength:"1" maxLength:"200" doc:"The account's login."`
		Password string `json:"password" minLength:"1" maxLength:"72"`
	}
}

type sessionOutput struct {
	Cookies      []string `header:"Set-Cookie"`
	CacheControl string   `header:"Cache-Control"`
	Body         SessionBody
}

type signOutOutput struct {
	Location     string   `header:"Location"`
	Cookies      []string `header:"Set-Cookie"`
	CacheControl string   `header:"Cache-Control"`
}

type exchangeInput struct {
	Body struct {
		Assertion string `json:"assertion" minLength:"1" maxLength:"8192" doc:"An Ed25519 assertion addressed to this board."`
	}
}

type exchangeOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         struct {
		AccessToken string    `json:"accessToken"`
		TokenType   string    `json:"tokenType"`
		Expires     time.Time `json:"expires"`
	}
}

type passwordInput struct {
	Body struct {
		Current string `json:"current" minLength:"1" maxLength:"72"`
		Next    string `json:"next" minLength:"1" maxLength:"72"`
	}
}

type ownSessionsInput struct {
	After string `query:"after"`
	Limit int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
}

type ownSessionInput struct {
	Session string `path:"session"`
}

type ownSessionsOutput struct {
	Body struct {
		Items []access.Session `json:"items"`
		Next  string           `json:"next,omitempty"`
	}
}

// mountPublic registers what a caller can reach before it is anybody: signing
// in, exchanging an assertion, and the health check a monitor reads.
func (s *Server) mountPublic(group huma.API) {
	s.mountOIDC(group)
	mountOpen(group, huma.Operation{
		OperationID: "login", Method: http.MethodPost, Path: "/auth/login",
		Summary: "Log in", MaxBodyBytes: 4096,
		Description: "Opens a session for a person. The credential is set as a host-only cookie; the body carries the account and the CSRF token that must accompany later changes.",
	}, s.signIn)

	mountOpen(group, huma.Operation{
		OperationID: "exchange-assertion", Method: http.MethodPost, Path: "/auth/token",
		Summary: "Exchange a signed assertion for an access token", MaxBodyBytes: 16384,
		Description: "A service account signs a short assertion addressed to this board and receives a short-lived access token. One signature buys one token.",
	}, s.exchange)

	mountOpen(group, huma.Operation{
		OperationID: "health", Method: http.MethodGet, Path: "/health",
		Summary:     "Report whether the board is serving",
		Description: "Public. It reports which components answer, without addresses or the errors behind them.",
	}, s.health)

	mountOpen(group, huma.Operation{
		OperationID: "read-ca", Method: http.MethodGet, Path: "/ca",
		Summary:     "Download the generated root certificate",
		Description: "Return the generated root certificate in PEM format. Return 404 when HTTPS is disabled or an operator-supplied certificate is used. Authentication is not required.",
		Errors:      []int{http.StatusNotFound},
	}, s.readCA)
}

// mountSession registers what a caller does with its own credential.
func (s *Server) mountSession(group huma.API) {
	mountAuthenticated(group, huma.Operation{
		OperationID: "me", Method: http.MethodGet, Path: "/auth/me",
		Summary: "Read your own identity and session",
	}, s.readSession)

	mountAuthenticated(group, huma.Operation{
		OperationID: "renew", Method: http.MethodPost, Path: "/auth/renew",
		Summary:     "Renew your own session",
		Description: "Replaces the session with a new one. The previous credential stops working.",
	}, s.renewSession)

	mountAuthenticated(group, huma.Operation{
		OperationID: "logout", Method: http.MethodPost, Path: "/auth/logout",
		Summary: "Log out", DefaultStatus: http.StatusNoContent,
	}, s.signOut)

	mountAuthenticated(group, huma.Operation{
		OperationID: "change-password", Method: http.MethodPut, Path: "/auth/password",
		Summary: "Change your own password", DefaultStatus: http.StatusNoContent, MaxBodyBytes: 4096,
		Description: "Requires the current password. Every session this account holds is revoked, including the one making the request.",
	}, s.changePassword)

	mountAuthenticated(group, huma.Operation{
		OperationID: "list-own-sessions", Method: http.MethodGet, Path: "/auth/sessions",
		Summary: "List your own sessions",
	}, func(ctx context.Context, in *ownSessionsInput) (*ownSessionsOutput, error) {
		caller, ok := CallerOf(ctx)
		if !ok || caller.Kind != access.OfUser {
			return nil, NewError(Forbidden, "listing sessions needs a person's session")
		}
		sessions, err := s.options.Accounts.ListSessions(ctx, caller.ID, in.After, in.Limit, s.options.Now())
		if err != nil {
			return nil, s.apiError(ctx, "list your sessions", err)
		}
		answer := &ownSessionsOutput{}
		answer.Body.Items = sessions
		if len(sessions) == in.Limit {
			answer.Body.Next = sessions[len(sessions)-1].ID
		}
		return answer, nil
	})

	mountAuthenticated(group, huma.Operation{
		OperationID: "revoke-own-session", Method: http.MethodDelete, Path: "/auth/sessions/{session}",
		Summary: "Revoke one of your own sessions", DefaultStatus: http.StatusNoContent,
		Description: "Addresses only the caller's own sessions; it cannot cross account ownership.",
	}, func(ctx context.Context, in *ownSessionInput) (*struct{}, error) {
		caller, found := CallerOf(ctx)
		if !found || caller.Kind != access.OfUser {
			return nil, NewError(Forbidden, "revoking a session needs a person's session")
		}
		return nil, s.apiError(ctx, "revoke the session", s.options.Accounts.RevokeSession(ctx, in.Session, caller.ID))
	})
}

func (s *Server) signIn(ctx context.Context, in *signInInput) (*sessionOutput, error) {
	// Signing in changes something: it must come from the interface this board
	// serves, not from a page that happens to be open elsewhere.
	if err := s.options.Guard.CheckOrigin(in.Origin); err != nil {
		return nil, s.apiError(ctx, "sign in", err)
	}
	login, err := s.options.Accounts.Login(ctx, in.Body.Account, in.Body.Password, s.options.Now())
	if err != nil {
		return nil, s.apiError(ctx, "sign in", err)
	}
	identity, err := s.options.Accounts.GetIdentity(ctx, login.Session.Account, access.OfUser)
	if err != nil {
		return nil, s.apiError(ctx, "sign in", err)
	}
	permissions, err := s.options.Accounts.ResolvePermissions(ctx, identity.Roles)
	if err != nil {
		return nil, s.apiError(ctx, "sign in", err)
	}
	out := sessionAnswer(login, accountOf(identity), permissions)
	if s.options.OIDC != nil {
		out.Cookies = append(out.Cookies, oidcMode(""))
	}
	return out, nil
}

func (s *Server) readSession(ctx context.Context, _ *struct{}) (*struct {
	CacheControl string `header:"Cache-Control"`
	Body         SessionBody
}, error) {
	caller, found := CallerOf(ctx)
	if !found {
		return nil, NewError(Forbidden, "a credential is required")
	}
	answer := &struct {
		CacheControl string `header:"Cache-Control"`
		Body         SessionBody
	}{CacheControl: "no-store"}
	answer.Body = SessionBody{
		Account: Account{
			ID: caller.ID, Name: caller.Name, Kind: caller.Kind,
			Roles: caller.Roles, Enabled: true,
		},
		Expires:     caller.Expires,
		CSRF:        caller.CSRF,
		Permissions: caller.Permissions,
	}
	return answer, nil
}

func (s *Server) renewSession(ctx context.Context, _ *struct{}) (*sessionOutput, error) {
	caller, found := CallerOf(ctx)
	if !found || caller.AuthMethod != access.BySession {
		return nil, NewError(Forbidden, "renewing needs a browser session")
	}
	login, err := s.options.Accounts.RenewSession(ctx, caller.Session, caller.ID, s.options.Now())
	if err != nil {
		return nil, s.apiError(ctx, "renew the session", err)
	}
	account := Account{ID: caller.ID, Name: caller.Name, Kind: caller.Kind, Roles: caller.Roles, Enabled: true}
	return sessionAnswer(login, account, caller.Permissions), nil
}

func (s *Server) signOut(ctx context.Context, in *logoutInput) (*signOutOutput, error) {
	caller, found := CallerOf(ctx)
	if !found || caller.AuthMethod != access.BySession {
		return nil, NewError(Forbidden, "signing out needs a browser session")
	}
	if err := s.options.Accounts.RevokeSession(ctx, caller.Session, caller.ID); err != nil {
		return nil, s.apiError(ctx, "sign out", err)
	}
	out := &signOutOutput{Cookies: []string{clearedCookie()}, CacheControl: "no-store"}
	if in.Mode == "active" && s.options.OIDC != nil {
		out.Cookies = append(out.Cookies, oidcMode("reauth"))
		out.Location = s.options.OIDC.LogoutURL(ctx)
	}
	return out, nil
}

func (s *Server) changePassword(ctx context.Context, in *passwordInput) (*struct{}, error) {
	caller, found := CallerOf(ctx)
	if !found || caller.Kind != access.OfUser {
		return nil, NewError(Forbidden, "changing a password needs a person's session")
	}
	err := s.options.Accounts.ChangeOwnPassword(ctx, caller.ID, in.Body.Current, in.Body.Next, s.options.Now())
	return nil, s.apiError(ctx, "change the password", err)
}

func (s *Server) exchange(ctx context.Context, in *exchangeInput) (*exchangeOutput, error) {
	login, err := s.options.Accounts.Exchange(ctx, in.Body.Assertion, s.options.APIURL, s.options.Now())
	if err != nil {
		return nil, s.apiError(ctx, "exchange the assertion", err)
	}
	answer := &exchangeOutput{CacheControl: "no-store"}
	answer.Body.AccessToken = login.Token
	answer.Body.TokenType = "Bearer"
	answer.Body.Expires = login.Session.Expires
	return answer, nil
}

// sessionAnswer sets the session cookie and says who now holds it.
func sessionAnswer(login access.Login, account Account, permissions []access.Permission) *sessionOutput {
	cookie := browserCookie(login)
	return &sessionOutput{
		Cookies: []string{cookie}, CacheControl: "no-store",
		Body: SessionBody{Account: account, Expires: login.Session.Expires, CSRF: login.CSRF, Permissions: permissions},
	}
}

func browserCookie(login access.Login) string {
	cookie := &http.Cookie{
		Name: sessionCookie, Value: login.Token, Path: "/",
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Expires: login.Session.Expires,
	}
	return cookie.String()
}

// clearedCookie removes the session cookie from the browser.
func clearedCookie() string {
	return (&http.Cookie{
		Name: sessionCookie, Path: "/", Secure: true, HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: -1,
	}).String()
}

// accountOf presents a stored identity.
func accountOf(identity access.Identity) Account {
	return Account{
		ID: identity.ID, Name: identity.DisplayName(), Kind: identity.Kind,
		Roles: identity.Roles, Enabled: identity.Enabled,
	}
}

// A HealthBody says whether the board is serving. It names components and
// whether they answer, and nothing about where they are or why they failed:
// this route is public.
type HealthBody struct {
	Serving    bool              `json:"serving"`
	Components map[string]string `json:"components" doc:"Each component, and whether it answers."`
}

func (s *Server) health(ctx context.Context, _ *struct{}) (*struct {
	Status       int
	CacheControl string `header:"Cache-Control"`
	Body         HealthBody
}, error) {
	body := HealthBody{Serving: true, Components: map[string]string{}}
	for _, component := range s.options.Health {
		if err := component.Check(); err != nil {
			// The failure itself goes to the log, where an operator can read
			// the address or the path it mentions.
			s.options.Log.ErrorContext(ctx, "a component is not answering",
				"component", component.Name, "error", err.Error())
			body.Serving = false
			body.Components[component.Name] = "unavailable"
			continue
		}
		body.Components[component.Name] = "ok"
	}
	answer := &struct {
		Status       int
		CacheControl string `header:"Cache-Control"`
		Body         HealthBody
	}{Status: http.StatusOK, CacheControl: "no-store", Body: body}
	if !body.Serving {
		answer.Status = http.StatusServiceUnavailable
	}
	return answer, nil
}
