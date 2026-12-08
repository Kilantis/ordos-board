//go:build integration

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
)

// adminClient starts a real board and server, creates its administrator,
// signs in, and returns an authenticated remoteClient pointed at it, so a
// remote command can be called directly against a live server the same way
// runRemote would call it. Signing in checks the request's Origin against the
// board's own configured api-url, so the listener is bound first and api-url
// is set from its real address, rather than the placeholder origin
// working(t)'s config uses for tests that never sign in over HTTP.
func adminClient(t *testing.T) (*remoteClient, *board) {
	t.Helper()
	directory := t.TempDir()
	if err := os.MkdirAll(filepath.Join(directory, "data", "store"), 0o755); err != nil {
		t.Fatalf("preparing the working directory: %v", err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserving a listener: %v", err)
	}
	apiURL := "http://" + listener.Addr().String()
	write(t, directory, "config.yaml", fmt.Sprintf(`
listen: 127.0.0.1:0
api-url: %s
https: false
database:
  sqlite:
    path: data/ordos-board.db
store:
  disk:
    path: data/store
`, apiURL))
	write(t, directory, "secrets.yaml", "store:\n")

	b, err := open(t.Context(), directory)
	if err != nil {
		t.Fatalf("opening the board: %v", err)
	}
	t.Cleanup(func() { b.Close() })
	if err := b.accounts.RecoverAdministrator(t.Context(), "ana", "a long enough password", time.Now()); err != nil {
		t.Fatalf("creating the administrator: %v", err)
	}
	server, err := b.server(directory, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("building the server: %v", err)
	}
	answering := &httptest.Server{Listener: listener, Config: &http.Server{Handler: server}}
	answering.Start()
	t.Cleanup(answering.Close)

	client := &remoteClient{server: answering.URL, http: answering.Client()}
	token, expires, session, err := signIn(t.Context(), client, "ana", "a long enough password")
	if err != nil {
		t.Fatalf("signing in: %v", err)
	}
	client.credential = storedCredential{
		Server: answering.URL, Kind: credentialSession, Account: session.Account.ID,
		Token: token, CSRF: session.CSRF, Expires: expires,
	}
	return client, b
}

func TestGeneratedCredentialsAuthenticate(t *testing.T) {
	client, b := adminClient(t)
	sa := identityCommands{noun: "service-account", path: "/iam/serviceAccounts"}
	if err := sa.create(t.Context(), client, io.Discard, []string{"ordos-ci"}); err != nil {
		t.Fatalf("creating the service account: %v", err)
	}

	output := filepath.Join(t.TempDir(), "credentials.json")
	if err := sa.keyGenerate(t.Context(), client, io.Discard, []string{"ordos-ci", "key-1", "--output", output}); err != nil {
		t.Fatalf("generating credentials: %v", err)
	}
	info, err := os.Stat(output)
	if err != nil {
		t.Fatalf("stat the credentials file: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0600 {
		t.Errorf("the credentials file is mode %o, want 0600", mode)
	}

	raw, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("reading the credentials file: %v", err)
	}
	var stored access.ServiceCredentials
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatalf("decoding the credentials file: %v", err)
	}
	if stored.Account != "ordos-ci" || stored.KeyID != "key-1" || stored.PrivateKey == "" {
		t.Fatalf("the credentials file holds %+v", stored)
	}

	// The downloaded private key must actually authenticate: sign an
	// assertion with it, addressed the same way `ordos-board login --credentials`
	// addresses one, and exchange it for an access token.
	assertion, err := stored.Assertion(b.settings.APIURL, time.Now())
	if err != nil {
		t.Fatalf("signing an assertion: %v", err)
	}
	var exchanged struct {
		AccessToken string `json:"accessToken"`
	}
	anonymous := &remoteClient{server: client.server, http: client.http}
	if err := anonymous.call(t.Context(), http.MethodPost, "/auth/token", nil,
		map[string]string{"assertion": assertion}, &exchanged); err != nil {
		t.Fatalf("exchanging the downloaded credentials: %v", err)
	}
	if exchanged.AccessToken == "" {
		t.Error("the exchange returned no access token")
	}
}

func TestUserUpdatePreservesFieldsNotGiven(t *testing.T) {
	client, _ := adminClient(t)
	users := identityCommands{noun: "user", path: "/iam/users"}
	if err := users.create(t.Context(), client, io.Discard,
		[]string{"beatriz", "--name", "Beatriz", "--password", "a long enough password"}); err != nil {
		t.Fatalf("creating the account: %v", err)
	}
	// Roles are assigned separately, through bindings.
	if err := bindingCreate(t.Context(), client, io.Discard, []string{"beatriz", "--role", "reader"}); err != nil {
		t.Fatalf("binding a role: %v", err)
	}

	if err := users.update(t.Context(), client, io.Discard, []string{"beatriz", "--enabled", "false"}); err != nil {
		t.Fatalf("disabling the account: %v", err)
	}

	var read struct {
		Name    string   `json:"name"`
		Roles   []string `json:"roles"`
		Enabled bool     `json:"enabled"`
	}
	if err := client.call(t.Context(), http.MethodGet, "/iam/users/beatriz", nil, nil, &read); err != nil {
		t.Fatalf("reading the account: %v", err)
	}
	if read.Enabled {
		t.Error("the account is still enabled")
	}
	if read.Name != "Beatriz" || len(read.Roles) != 1 || read.Roles[0] != "reader" {
		t.Errorf("updating without --name changed the name or the roles it does not touch: %+v", read)
	}
}

func TestResetOwnPassword(t *testing.T) {
	client, _ := adminClient(t)
	users := identityCommands{noun: "user", path: "/iam/users"}
	if err := users.update(t.Context(), client, io.Discard,
		[]string{"ana", "--password", "a different long password"}); err != nil {
		t.Fatal(err)
	}
	anonymous := &remoteClient{server: client.server, http: client.http}
	if _, _, _, err := signIn(t.Context(), anonymous, "ana", "a different long password"); err != nil {
		t.Fatalf("sign in with the new password: %v", err)
	}
}
