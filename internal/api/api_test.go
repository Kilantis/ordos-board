//go:build integration

package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"code.kilantis.com/ordos-board/internal/access"
	accessStore "code.kilantis.com/ordos-board/internal/access/store"
	"code.kilantis.com/ordos-board/internal/api"
	"code.kilantis.com/ordos-board/internal/calls"
	callStore "code.kilantis.com/ordos-board/internal/calls/store"
	configurationStore "code.kilantis.com/ordos-board/internal/configuration/store"
	"code.kilantis.com/ordos-board/internal/db"
	discussionStore "code.kilantis.com/ordos-board/internal/discussion/store"
	intentStore "code.kilantis.com/ordos-board/internal/intent/store"
	notificationStore "code.kilantis.com/ordos-board/internal/notification/store"
	proofStore "code.kilantis.com/ordos-board/internal/proof/store"
	"code.kilantis.com/ordos-board/internal/storage"
)

// The board is served over HTTP against a real database and a real object
// store: what these tests are about is the contract a caller meets, including
// the constraints only a database establishes.

const origin = "https://ordos-board.example.net"

const password = "a long enough password"

// board is a running server and the pieces a test needs to set it up.
type board struct {
	server   *httptest.Server
	accounts *accessStore.Store
	database *db.Database
	now      time.Time
}

func serve(t *testing.T) *board {
	t.Helper()
	return serveWith(t, nil)
}

// serveWith serves a board whose options a test adjusts before the server is
// built.
func serveWith(t *testing.T, adjust func(*api.Options)) *board {
	t.Helper()
	database, err := db.Memory(t.Context())
	if err != nil {
		t.Fatalf("opening the database: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	for _, schema := range []func() (string, fs.FS, error){
		configurationStore.Schema, accessStore.Schema, intentStore.Schema,
		proofStore.Schema, discussionStore.Schema, callStore.Schema, notificationStore.Schema,
	} {
		name, files, err := schema()
		if err != nil {
			t.Fatalf("reading a schema: %v", err)
		}
		if err := database.Migrate(t.Context(), name, files); err != nil {
			t.Fatalf("migrating %s: %v", name, err)
		}
	}
	objects, err := storage.OnDisk(storage.Disk{Path: t.TempDir()})
	if err != nil {
		t.Fatalf("opening the object store: %v", err)
	}
	t.Cleanup(func() { objects.Close() })

	// Use the ORD prefix so tests can predict assigned intent IDs.
	config := configurationStore.New(database)
	current, err := config.Read(t.Context())
	if err != nil {
		t.Fatalf("reading the configuration: %v", err)
	}
	current.IDPrefix = "ORD"
	if _, err := config.Save(t.Context(), current, current.Version, nil, time.Now()); err != nil {
		t.Fatalf("setting the intent prefix: %v", err)
	}

	guard, err := access.NewGuard(origin)
	if err != nil {
		t.Fatalf("building the guard: %v", err)
	}
	accounts, err := accessStore.NewWithPasswordCost(database, bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	one := &board{accounts: accounts, database: database, now: time.Now()}
	keys, err := configurationStore.NewSigningKeys(database, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if err := keys.Ensure(t.Context(), one.now); err != nil {
		t.Fatal(err)
	}
	options := api.Options{
		SigningKeys: keys,
		Guard:       guard, APIURL: origin,
		Accounts:      one.accounts,
		Configuration: configurationStore.New(database),
		Intents:       intentStore.New(database),
		Proofs:        proofStore.New(database, objects.Files()),
		Discussion:    discussionStore.New(database, objects.Files()),
		Notifications: notificationStore.New(database),
		Deliveries:    callStore.New(database),
		Sender:        calls.NewSender(access.ServiceCredentials{}, origin, nil),
		Health: []api.Component{
			{Name: "database", Check: func() error { return database.CheckHealth(t.Context()) }},
			{Name: "store", Check: func() error { return objects.CheckHealth(t.Context()) }},
		},
		Log: slog.New(slog.DiscardHandler),
		Now: func() time.Time { return one.now },
	}
	if adjust != nil {
		adjust(&options)
	}
	handler, err := api.New(options)
	if err != nil {
		t.Fatalf("building the server: %v", err)
	}
	workerCtx, stopWorker := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { defer close(stopped); handler.DeliverWebhooks(workerCtx) }()
	t.Cleanup(func() { stopWorker(); <-stopped })
	one.server = httptest.NewServer(handler)
	t.Cleanup(one.server.Close)
	return one
}

// account creates a person and returns a caller signed in as them.
func (b *board) account(t *testing.T, login string, role access.Role) *caller {
	t.Helper()
	identity := access.Identity{ID: login, Kind: access.OfUser, Roles: []access.Role{role}, Name: login, Enabled: true}
	if err := b.accounts.CreateIdentity(t.Context(), identity, password, b.now); err != nil {
		t.Fatalf("creating %s: %v", login, err)
	}
	return b.signIn(t, login)
}

// program creates a service account and returns a caller holding its token.
func (b *board) program(t *testing.T, name string, role access.Role) *caller {
	t.Helper()
	identity := access.Identity{ID: name, Kind: access.OfService, Roles: []access.Role{role}, Name: name, Enabled: true}
	if err := b.accounts.CreateIdentity(t.Context(), identity, "", b.now); err != nil {
		t.Fatalf("creating %s: %v", name, err)
	}
	private, public, err := access.GenerateServiceCredentials(name, "key")
	if err != nil {
		t.Fatalf("generating credentials: %v", err)
	}
	if _, err := b.accounts.AddKey(t.Context(), name, "key", public, b.now); err != nil {
		t.Fatalf("registering the key: %v", err)
	}
	assertion, err := private.Assertion(origin, b.now)
	if err != nil {
		t.Fatalf("signing the assertion: %v", err)
	}
	one := &caller{board: b}
	answer := one.send(t, request{method: http.MethodPost, path: "/auth/token",
		body: map[string]any{"assertion": assertion}})
	if answer.status != http.StatusOK {
		t.Fatalf("exchanging the assertion: %d %s", answer.status, answer.raw)
	}
	var issued struct {
		AccessToken string `json:"accessToken"`
	}
	answer.into(t, &issued)
	one.token = issued.AccessToken
	return one
}

// signIn opens a session for an existing account.
func (b *board) signIn(t *testing.T, login string) *caller {
	t.Helper()
	one := &caller{board: b}
	answer := one.send(t, request{method: http.MethodPost, path: "/auth/login", origin: origin,
		body: map[string]any{"account": login, "password": password}})
	if answer.status != http.StatusOK {
		t.Fatalf("signing %s in: %d %s", login, answer.status, answer.raw)
	}
	for _, cookie := range answer.cookies {
		if cookie.Name == "__Host-ordos-board-session" {
			one.session = cookie.Value
		}
	}
	var body struct {
		CSRF string `json:"csrf"`
	}
	answer.into(t, &body)
	one.csrf = body.CSRF
	if one.session == "" || one.csrf == "" {
		t.Fatalf("signing in returned no credential: %s", answer.raw)
	}
	return one
}

// A caller is somebody making requests: a browser session or a service token.
type caller struct {
	board   *board
	session string
	csrf    string
	token   string
}

// A request is what a test sends.
type request struct {
	method  string
	path    string
	body    any
	raw     []byte
	origin  string
	headers map[string]string
	// noCSRF leaves the CSRF token out, to test what depends on it.
	noCSRF bool
}

// An answer is what came back.
type answer struct {
	status  int
	raw     string
	cookies []*http.Cookie
	header  http.Header
}

// into decodes the answer's body.
func (a answer) into(t *testing.T, value any) {
	t.Helper()
	if err := json.Unmarshal([]byte(a.raw), value); err != nil {
		t.Fatalf("reading the answer %q: %v", a.raw, err)
	}
}

// failure decodes the answer as a refusal.
func (a answer) failure(t *testing.T) api.Failure {
	t.Helper()
	var refusal api.Failure
	a.into(t, &refusal)
	return refusal
}

// send makes one request as this caller.
func (c *caller) send(t *testing.T, ask request) answer {
	t.Helper()
	return c.board.request(t, c, ask)
}

// get is the common case of reading something.
func (c *caller) get(t *testing.T, path string) answer {
	t.Helper()
	return c.send(t, request{method: http.MethodGet, path: path})
}

// request sends one request, with whatever credential the caller holds.
func (b *board) request(t *testing.T, who *caller, ask request) answer {
	t.Helper()
	body := ask.raw
	if ask.body != nil {
		encoded, err := json.Marshal(ask.body)
		if err != nil {
			t.Fatalf("encoding the request: %v", err)
		}
		body = encoded
	}
	method := ask.method
	if method == "" {
		method = http.MethodGet
	}
	built, err := http.NewRequestWithContext(t.Context(), method, b.server.URL+"/api/v1"+ask.path, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("building the request: %v", err)
	}
	if body != nil {
		built.Header.Set("Content-Type", "application/json")
	}
	for name, value := range ask.headers {
		built.Header.Set(name, value)
	}
	if who != nil {
		if who.token != "" {
			built.Header.Set("Authorization", "Bearer "+who.token)
		}
		if who.session != "" {
			built.AddCookie(&http.Cookie{Name: "__Host-ordos-board-session", Value: who.session})
			if !ask.noCSRF {
				built.Header.Set("X-CSRF-Token", who.csrf)
			}
			// A browser sends its origin with everything it submits.
			if built.Header.Get("Origin") == "" && method != http.MethodGet {
				built.Header.Set("Origin", origin)
			}
		}
	}
	if ask.origin != "" {
		built.Header.Set("Origin", ask.origin)
	}
	answered, err := b.server.Client().Do(built)
	if err != nil {
		t.Fatalf("sending the request: %v", err)
	}
	defer answered.Body.Close()
	read, err := io.ReadAll(answered.Body)
	if err != nil {
		t.Fatalf("reading the answer: %v", err)
	}
	return answer{status: answered.StatusCode, raw: string(read),
		cookies: answered.Cookies(), header: answered.Header}
}

// anonymous makes a request with no credential at all.
func (b *board) anonymous(t *testing.T, ask request) answer {
	t.Helper()
	return b.request(t, nil, ask)
}

// intent creates an intent and checks its assigned ID against wantID.
func (c *caller) intent(t *testing.T, wantID, title string) string {
	t.Helper()
	answered := c.send(t, request{method: http.MethodPost, path: "/intents",
		body: map[string]any{"title": title, "want": "something somebody wants"}})
	if answered.status != http.StatusCreated {
		t.Fatalf("writing the intent %s: %d %s", wantID, answered.status, answered.raw)
	}
	var created struct {
		ID string `json:"id"`
	}
	answered.into(t, &created)
	if created.ID != wantID {
		t.Fatalf("the board assigned %s, want %s (check creation order)", created.ID, wantID)
	}
	return created.ID
}

// recording is a document shaped like the file ordos writes.
func recording(intent string, run int, tip string) []byte {
	document := map[string]any{
		"id": intent, "title": "A job runs in a container of its own",
		"run": run, "context": tip,
		"sections": []map[string]any{
			{"type": "scenarios", "title": "CLI", "surface": "cli", "scenarios": []map[string]any{{"id": "report", "title": "the command reports the job", "status": "passed", "steps": []map[string]any{{"type": "cli", "title": "Read job", "data": map[string]any{"command": "ordos jobs read job-1", "exit": 0}}}}}},
		},
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		panic(err)
	}
	return encoded
}

// mustStatus fails unless the answer has the status expected of it.
func mustStatus(t *testing.T, answered answer, want int, doing string) {
	t.Helper()
	if answered.status != want {
		t.Fatalf("%s: got %d %s, want %d", doing, answered.status, strings.TrimSpace(answered.raw), want)
	}
}

// describe is a diagnostic for an unexpected answer.
func describe(answered answer) string {
	return fmt.Sprintf("%d %s", answered.status, strings.TrimSpace(answered.raw))
}
