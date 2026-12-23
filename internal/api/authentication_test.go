//go:build integration

package api_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	accessStore "code.kilantis.com/ordos-board/internal/access/store"
	"code.kilantis.com/ordos-board/internal/api"
)

func TestSigningInOpensASessionAndSaysWhoYouAre(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)

	answered := ana.get(t, "/auth/me")
	mustStatus(t, answered, http.StatusOK, "reading the session")
	var body struct {
		Account struct {
			ID    string   `json:"id"`
			Roles []string `json:"roles"`
			Kind  string   `json:"kind"`
		} `json:"account"`
		CSRF string `json:"csrf"`
	}
	answered.into(t, &body)
	if body.Account.ID != "ana" || len(body.Account.Roles) != 1 || body.Account.Roles[0] != "admin" || body.Account.Kind != "user" {
		t.Errorf("the session says %+v", body.Account)
	}
	if body.CSRF == "" {
		t.Error("the session was returned without the token a change has to carry")
	}
	// The credential itself is in the cookie and never in a body a script could
	// read from a page.
	if contains(answered.raw, ana.session) {
		t.Error("the session credential was returned in the body")
	}
	if control := answered.header.Get("Cache-Control"); control != "no-store" {
		t.Errorf("a session answer is cached: %q", control)
	}
}

func TestSessionCookieIsHostOnlyAndUnreadableToScripts(t *testing.T) {
	board := serve(t)
	board.account(t, "ana", access.RoleAdmin)
	answered := board.anonymous(t, request{method: http.MethodPost, path: "/auth/login", origin: origin,
		body: map[string]any{"account": "ana", "password": password}})
	mustStatus(t, answered, http.StatusOK, "signing in")
	for _, cookie := range answered.cookies {
		if cookie.Name != "__Host-ordos-board-session" {
			continue
		}
		if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" {
			t.Errorf("the session cookie is %+v", cookie)
		}
		return
	}
	t.Fatal("signing in set no session cookie")
}

// A page on another site must not be able to use the browser's own credential.
func TestChangesFromAnotherOriginAreRefused(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)

	answered := ana.send(t, request{method: http.MethodPost, path: "/intents",
		origin: "https://elsewhere.example.net",
		body:   map[string]any{"id": "ORD-1", "title": "Something"}})
	mustStatus(t, answered, http.StatusForbidden, "writing from another origin")
	if code := answered.failure(t).Code; code != api.Forbidden {
		t.Errorf("the refusal is %s, want FORBIDDEN", code)
	}
	// Signing in is a change too: a foreign page must not be able to open a
	// session in the browser it is running in.
	refused := board.anonymous(t, request{method: http.MethodPost, path: "/auth/login",
		origin: "https://elsewhere.example.net",
		body:   map[string]any{"account": "ana", "password": password}})
	mustStatus(t, refused, http.StatusForbidden, "signing in from another origin")
}

// The cookie travels on its own; the token proves the request came from the
// interface rather than from a page that merely provoked the browser.
func TestChangesNeedTheSessionToken(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)

	answered := ana.send(t, request{method: http.MethodPost, path: "/intents", noCSRF: true,
		origin: origin, body: map[string]any{"id": "ORD-1", "title": "Something"}})
	mustStatus(t, answered, http.StatusForbidden, "writing without the session token")
	// Reading needs no token: a page reads before anybody submits anything.
	mustStatus(t, ana.send(t, request{path: "/intents", noCSRF: true}), http.StatusOK, "reading without the token")
}

func TestSignedOutSessionStopsWorking(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)

	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/auth/logout"}),
		http.StatusNoContent, "signing out")
	mustStatus(t, ana.get(t, "/auth/me"), http.StatusForbidden, "reading the session afterwards")
}

func TestExpiredSessionIsRefused(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	mustStatus(t, ana.get(t, "/intents"), http.StatusOK, "reading with a fresh session")

	board.now = board.now.Add(accessStore.SessionLifetime + time.Minute)
	mustStatus(t, ana.get(t, "/intents"), http.StatusForbidden, "reading with an expired session")
}

func TestRenewingReplacesTheCredential(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	stale := ana.session

	answered := ana.send(t, request{method: http.MethodPost, path: "/auth/renew"})
	mustStatus(t, answered, http.StatusOK, "renewing")
	var session api.SessionBody
	answered.into(t, &session)
	if !session.Account.Enabled {
		t.Error("renewal reports the authenticated account as disabled")
	}
	renewed := ""
	for _, cookie := range answered.cookies {
		if cookie.Name == "__Host-ordos-board-session" {
			renewed = cookie.Value
		}
	}
	if renewed == "" || renewed == stale {
		t.Fatalf("renewing returned %q", renewed)
	}
	old := &caller{board: board, session: stale, csrf: ana.csrf}
	mustStatus(t, old.get(t, "/auth/me"), http.StatusForbidden, "reading with the replaced credential")
}

// Changing a password is how somebody responds to a credential they believe
// somebody else has, so every session goes, including the one asking.
func TestChangingYourPasswordEndsEverySession(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	elsewhere := board.signIn(t, "ana")

	refused := ana.send(t, request{method: http.MethodPut, path: "/auth/password",
		body: map[string]any{"current": "not the password", "next": "another long password"}})
	mustStatus(t, refused, http.StatusForbidden, "changing a password without the current one")

	answered := ana.send(t, request{method: http.MethodPut, path: "/auth/password",
		body: map[string]any{"current": password, "next": "another long password"}})
	mustStatus(t, answered, http.StatusNoContent, "changing the password")
	mustStatus(t, ana.get(t, "/auth/me"), http.StatusForbidden, "the session that made the change")
	mustStatus(t, elsewhere.get(t, "/auth/me"), http.StatusForbidden, "the other session")
}

// A service account signs an assertion addressed to this board and receives a
// short token. One signature buys one token.
func TestServiceAccountAuthenticatesWithAnAssertion(t *testing.T) {
	board := serve(t)
	ordos := board.program(t, "ordos", access.RoleIntegration)

	answered := ordos.get(t, "/auth/me")
	mustStatus(t, answered, http.StatusOK, "reading the session")
	var body struct {
		Account struct {
			ID    string   `json:"id"`
			Kind  string   `json:"kind"`
			Roles []string `json:"roles"`
		} `json:"account"`
	}
	answered.into(t, &body)
	if body.Account.ID != "ordos" || body.Account.Kind != "service" || len(body.Account.Roles) != 1 || body.Account.Roles[0] != "integration" {
		t.Errorf("the token identifies %+v", body.Account)
	}
	// A service account needs no origin: it presents its token deliberately.
	created := ordos.send(t, request{method: http.MethodPost, path: "/intents",
		body: map[string]any{"title": "Written by ordos"}})
	mustStatus(t, created, http.StatusCreated, "writing an intent as a service account")
}

func TestExpiredAccessTokenIsRefused(t *testing.T) {
	board := serve(t)
	ordos := board.program(t, "ordos", access.RoleIntegration)
	mustStatus(t, ordos.get(t, "/intents"), http.StatusOK, "reading with a fresh token")

	board.now = board.now.Add(accessStore.TokenLifetime + time.Minute)
	mustStatus(t, ordos.get(t, "/intents"), http.StatusForbidden, "reading with an expired token")
}

func TestRequestsWithoutACredentialAreRefused(t *testing.T) {
	board := serve(t)
	for _, path := range []string{"/intents", "/auth/me", "/settings", "/notifications"} {
		answered := board.anonymous(t, request{path: path})
		mustStatus(t, answered, http.StatusForbidden, "reading "+path+" with no credential")
		refusal := answered.failure(t)
		if refusal.Code != api.Forbidden {
			t.Errorf("%s: the refusal is %s", path, refusal.Code)
		}
		// Nothing about the API is described to somebody who has not
		// authenticated, including which permission would have been needed.
		if refusal.Args["permission"] != "" {
			t.Errorf("%s: the refusal names a permission: %v", path, refusal.Args)
		}
	}
}

// The health check is public, and says nothing about where anything is.
func TestHealthIsPublicAndSaysNothingPrivate(t *testing.T) {
	board := serve(t)
	answered := board.anonymous(t, request{path: "/health"})
	mustStatus(t, answered, http.StatusOK, "reading the health check")
	var body struct {
		Serving    bool              `json:"serving"`
		Components map[string]string `json:"components"`
	}
	answered.into(t, &body)
	if !body.Serving || body.Components["database"] != "ok" || body.Components["store"] != "ok" {
		t.Errorf("the health check reports %+v", body)
	}
}

func TestCAIsPublicAndAbsentByDefault(t *testing.T) {
	board := serve(t)
	answered := board.anonymous(t, request{path: "/ca"})
	mustStatus(t, answered, http.StatusNotFound, "reading the CA with none configured")
}

func TestUnknownRouteAnswersTheOneErrorFormat(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)

	missing := ana.get(t, "/nothing-here")
	mustStatus(t, missing, http.StatusNotFound, "reading a route that does not exist")
	if code := missing.failure(t).Code; code != api.NotFound {
		t.Errorf("the refusal is %s, want NOT_FOUND", code)
	}
	wrong := ana.send(t, request{method: http.MethodDelete, path: "/intents"})
	mustStatus(t, wrong, http.StatusMethodNotAllowed, "using a method a route does not have")
	if code := wrong.failure(t).Code; code != api.MethodNotAllowed {
		t.Errorf("the refusal is %s, want METHOD_NOT_ALLOWED", code)
	}
}

// contains reports whether an answer repeats a value.
func contains(body, value string) bool {
	return value != "" && strings.Contains(body, value)
}

// A session says when it stops working, so the interface can renew it rather
// than dropping somebody in the middle of writing.
func TestASessionSaysWhenItExpires(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)

	answered := ana.get(t, "/auth/me")
	mustStatus(t, answered, http.StatusOK, "reading the session")
	var body struct {
		Expires time.Time `json:"expires"`
	}
	answered.into(t, &body)
	want := board.now.Add(accessStore.SessionLifetime)
	if body.Expires.Sub(want).Abs() > time.Second {
		t.Errorf("the session expires at %s, want about %s", body.Expires, want)
	}

	// Renewing moves it, without the password being presented again.
	board.now = board.now.Add(11 * time.Hour)
	renewed := ana.send(t, request{method: http.MethodPost, path: "/auth/renew"})
	mustStatus(t, renewed, http.StatusOK, "renewing")
	var next struct {
		Expires time.Time `json:"expires"`
	}
	renewed.into(t, &next)
	if !next.Expires.After(body.Expires) {
		t.Errorf("the renewed session expires at %s, before %s", next.Expires, body.Expires)
	}
}

// A session says what the caller may do, so an interface can leave out what it
// would only be refused. It is a convenience: the routes check anyway.
func TestASessionSaysWhatTheCallerMayDo(t *testing.T) {
	board := serve(t)
	board.account(t, "ana", access.RoleAdmin)
	reader := board.account(t, "reader", access.RoleReader)

	answered := reader.get(t, "/auth/me")
	mustStatus(t, answered, http.StatusOK, "reading the session")
	var body struct {
		Permissions []string `json:"permissions"`
	}
	answered.into(t, &body)
	permissions := map[string]bool{}
	for _, one := range body.Permissions {
		permissions[one] = true
	}
	if !permissions["intents.get"] || !permissions["intents.comments.list"] {
		t.Errorf("a reader is told it holds %v", body.Permissions)
	}
	if permissions["intents.create"] || permissions["settings.update"] {
		t.Errorf("a reader is told it may write: %v", body.Permissions)
	}
	// What it is told matches what it is refused.
	mustStatus(t, reader.send(t, request{method: http.MethodPost, path: "/intents",
		body: map[string]any{"title": "No"}}), http.StatusForbidden,
		"a reader writing an intent")
}

func TestOIDCDisabledDoesNotOpenASession(t *testing.T) {
	board := serve(t)
	status := board.anonymous(t, request{method: http.MethodGet, path: "/auth/oidc"})
	mustStatus(t, status, http.StatusOK, "checking OIDC availability")
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	status.into(t, &body)
	if body.Enabled == nil || *body.Enabled {
		t.Fatal("expected OIDC to be disabled")
	}
	board.server.Client().CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for _, path := range []string{"/auth/oidc/start", "/auth/oidc/callback?code=example&state=unknown&session_state=x"} {
		answer := board.anonymous(t, request{method: http.MethodGet, path: path})
		mustStatus(t, answer, http.StatusSeeOther, "rejecting OIDC sign-in")
		if answer.header.Get("Location") != "/sign-in?oidc=failed" || len(answer.cookies) != 0 {
			t.Errorf("unexpected redirect or cookie for %s", path)
		}
	}
}
