// Package api serves the HTTP API, MCP tools and frontend.
// Middleware checks authentication and route permissions; handlers check resource ownership.
package api

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"

	"code.kilantis.com/ordos-board/internal/access"
	accessStore "code.kilantis.com/ordos-board/internal/access/store"
	"code.kilantis.com/ordos-board/internal/calls"
	callStore "code.kilantis.com/ordos-board/internal/calls/store"
	"code.kilantis.com/ordos-board/internal/configuration"
	configurationStore "code.kilantis.com/ordos-board/internal/configuration/store"
	discussionStore "code.kilantis.com/ordos-board/internal/discussion/store"
	"code.kilantis.com/ordos-board/internal/federation"
	intentStore "code.kilantis.com/ordos-board/internal/intent/store"
	notificationStore "code.kilantis.com/ordos-board/internal/notification/store"
	"code.kilantis.com/ordos-board/internal/oidcclient"
	proofStore "code.kilantis.com/ordos-board/internal/proof/store"
)

// Version is the API contract's version, which changes with the contract rather
// than with the build.
const Version = "1"

// routes is where every operation of the API lives.
const routes = "/api/v1"

// sessionCookie is host-only and carries a person's session. Its name commits
// the browser to that: a __Host- cookie cannot be set for another domain or
// path, so a neighbouring site cannot plant one.
const sessionCookie = "__Host-ordos-board-session"

// A Component is something the board depends on and can report on.
type Component struct {
	Name  string
	Check func() error
}

// Options supplies the server’s stores, credentials, frontend and runtime dependencies.
type Options struct {
	OIDC *oidcclient.Client
	// Guard authorizes callers against the origin the interface is served from.
	Guard *access.Guard
	// APIURL is that origin, and the audience a service account's assertion
	// must address.
	APIURL string

	Accounts      *accessStore.Store
	Configuration *configurationStore.Store
	Intents       *intentStore.Store
	Proofs        *proofStore.Store
	Discussion    *discussionStore.Store
	Notifications *notificationStore.Store

	// Sender delivers configured outgoing calls.
	Sender     *calls.Sender
	Deliveries *callStore.Store
	// Signing describes the board's own outgoing credentials. Only the public
	// half is ever reported.
	Signing     configuration.Signing
	SigningKeys *configurationStore.SigningKeys

	// CA contains the generated root certificate in PEM format, or nil.
	CA []byte

	// Interface is the built interface, served under the API. It may be nil,
	// which serves the API alone.
	Interface fs.FS

	// Health is what the health check reports on.
	Health []Component

	// Log receives panics and internal failures. Nil selects slog.Default.
	Log *slog.Logger
	// Now supplies the clock credentials are checked against. Nil selects
	// time.Now.
	Now func() time.Time
}

// A Server holds the routes, the middleware and the generated contract.
type Server struct {
	router     *chi.Mux
	api        huma.API
	options    Options
	federation *federation.Verifier
}

// New checks that the board has everything it serves with and builds the API.
func New(options Options) (*Server, error) {
	if err := options.usable(); err != nil {
		return nil, err
	}
	if options.Log == nil {
		options.Log = slog.Default()
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	installFormat()

	router := chi.NewMux()
	router.Use(recovering(options.Log))
	// chi answers these in plain text; the board answers one format everywhere.
	router.NotFound(func(w http.ResponseWriter, r *http.Request) {
		writeFailure(w, failureOf(http.StatusNotFound,
			fmt.Sprintf("no route serves %s %s", r.Method, truncateDiagnostic(r.URL.Path))))
	})
	router.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		writeFailure(w, failureOf(http.StatusMethodNotAllowed,
			fmt.Sprintf("the route %s does not accept %s", truncateDiagnostic(r.URL.Path), r.Method)))
	})

	config := apiConfig()

	server := &Server{
		router: router, api: humachi.New(router, config), options: options,
		federation: federation.NewVerifier(options.Accounts, options.Now),
	}
	server.mount()
	if err := server.mountMCP(); err != nil {
		return nil, err
	}
	if options.Interface != nil {
		server.serveInterface()
	}
	return server, nil
}

// usable reports a missing dependency at startup rather than on the request
// that first needs it.
func (o Options) usable() error {
	for _, dependency := range []struct {
		name    string
		present bool
	}{
		{"Guard", o.Guard != nil},
		{"APIURL", o.APIURL != ""},
		{"Accounts", o.Accounts != nil},
		{"Configuration", o.Configuration != nil},
		{"Intents", o.Intents != nil},
		{"Proofs", o.Proofs != nil},
		{"Discussion", o.Discussion != nil},
		{"Notifications", o.Notifications != nil},
		{"Sender", o.Sender != nil},
		{"Deliveries", o.Deliveries != nil},
	} {
		if !dependency.present {
			return fmt.Errorf("field %s: the server cannot start without it", dependency.name)
		}
	}
	return nil
}

// apiConfig describes the API the board serves: its security schemes, and no
// schema documents served over HTTP.
func apiConfig() huma.Config {
	config := huma.DefaultConfig("ordos-board", Version)
	config.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"accessToken": {
			Type: "http", Scheme: "bearer",
			Description: "A service account's short-lived access token, obtained by exchanging a signed assertion at /auth/token.",
		},
		"session": {
			Type: "apiKey", In: "cookie", Name: sessionCookie,
			Description: "A person's host-only, Secure, HttpOnly session cookie.",
		},
		"csrf": {
			Type: "apiKey", In: "header", Name: csrfHeader,
			Description: "The token issued with the session. A session change also has to come from the interface's own origin.",
		},
	}
	// OpenAPI and schema documents are not served over HTTP.
	config.OpenAPIPath = ""
	config.SchemasPath = ""
	config.DocsPath = ""
	// Huma's $schema injection would put a field in every body that the
	// declared types do not have.
	config.CreateHooks = nil
	// An unknown filter is a request for something other than what would be
	// answered, so it is refused rather than quietly ignored.
	config.RejectUnknownQueryParameters = true
	return config
}

// mount registers the public and authenticated API routes.
func (s *Server) mount() {
	public := huma.NewGroup(s.api, routes)
	s.mountPublic(public)
	s.mountJWKS(public)
	// The discovery document and the board's own keys sit at the origin's root,
	// where a receiver of a federation call looks for them.
	s.mountDiscovery(huma.NewGroup(s.api))

	group := huma.NewGroup(s.api, routes)
	group.UseMiddleware(s.authorize)
	group.UseSimpleModifier(s.security)
	s.mountSession(group)
	s.mountIdentities(group)
	s.mountRoles(group)
	s.mountIAMBindings(group)
	s.mountProcess(group)
	s.mountIntents(group)
	s.mountRuns(group)
	s.mountProofs(group)
	s.mountDiscussion(group)
	s.mountObjects(group)
	s.mountInstallation(group)
	s.mountNotifications(group)
	s.mountFederations(group)
}

// ServeHTTP answers one request.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.router.ServeHTTP(w, r) }

// permissionKey carries a route's permission on its operation, so one
// middleware reads what each route declared instead of every handler checking.
const permissionKey = "ordos-board.permission"

// mount registers a route with the permission it requires.
func mount[I, O any](to huma.API, want access.Permission, operation huma.Operation, handle func(context.Context, *I) (*O, error)) {
	if operation.Metadata == nil {
		operation.Metadata = map[string]any{}
	}
	operation.Metadata[permissionKey] = want
	if operation.Extensions == nil {
		operation.Extensions = map[string]any{}
	}
	// The contract says what each operation requires, which is how the
	// authority is reviewed without reading the server.
	operation.Extensions[permissionExtension] = want
	operation.Errors = append(operation.Errors, errorStatuses...)
	huma.Register(to, operation, handle)
}

// permissionExtension names, in the contract, the permission an operation
// requires; the interface decides what it shows from it.
const permissionExtension = "x-ordos-board-permission"

// mountReadMarker registers a change to the caller's own read markers. Its
// permission is a reading one, which alone would skip the session origin
// check, so the route is mounted as a change without a route permission and
// checks the permission itself; the contract still names it.
func mountReadMarker[I, O any](s *Server, to huma.API, want access.Permission, operation huma.Operation, handle func(context.Context, access.Caller, *I) (*O, error)) {
	if operation.Extensions == nil {
		operation.Extensions = map[string]any{}
	}
	operation.Extensions[permissionExtension] = want
	mountAuthenticated(to, operation, func(ctx context.Context, in *I) (*O, error) {
		caller, err := s.requirePermissions(ctx, want)
		if err != nil {
			return nil, err
		}
		return handle(ctx, caller, in)
	})
}

// mountAuthenticated registers a route that requires authentication without a route permission.
func mountAuthenticated[I, O any](to huma.API, operation huma.Operation, handle func(context.Context, *I) (*O, error)) {
	operation.Errors = append(operation.Errors, errorStatuses...)
	huma.Register(to, operation, handle)
}

// mountOpen registers a route outside authentication: signing in, exchanging an
// assertion, and the health check.
func mountOpen[I, O any](to huma.API, operation huma.Operation, handle func(context.Context, *I) (*O, error)) {
	operation.Security = []map[string][]string{}
	operation.Errors = append(operation.Errors, errorStatuses...)
	huma.Register(to, operation, handle)
}

// security declares how a route is authenticated in the generated contract.
func (s *Server) security(operation *huma.Operation) {
	browser := map[string][]string{"session": {}}
	if changes(operation.Method) {
		browser["csrf"] = []string{}
	}
	operation.Security = []map[string][]string{{"accessToken": {}}, browser}
}

// changes reports whether a method changes anything, which is what decides
// whether a browser session also has to prove where the request came from.
func changes(method string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}
