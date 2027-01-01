//go:build integration

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/storage/storetest"
)

// serveBucket starts a test bucket and returns the config.yaml and secrets.yaml
// sections that select it.
func serveBucket(t *testing.T) (config, secrets string) {
	t.Helper()
	s := storetest.Start(t).Settings()
	return fmt.Sprintf("store:\n  s3: {endpoint: %q, bucket: %q, region: %q}\n", s.Endpoint, s.Bucket, s.Region),
		fmt.Sprintf("store:\n  s3: {access-key: %q, secret-key: %q}\n", s.AccessKey, s.SecretKey)
}

// working writes a board's working directory. HTTPS is disabled because these
// tests call the handler directly.
func working(t *testing.T) string {
	t.Helper()
	store, credentials := serveBucket(t)
	directory := t.TempDir()
	if err := os.MkdirAll(filepath.Join(directory, "data"), 0o755); err != nil {
		t.Fatalf("preparing the working directory: %v", err)
	}
	write(t, directory, "config.yaml", `
listen: 127.0.0.1:0
api-url: https://ordos-board.example.net
https: false
database:
  sqlite:
    path: data/ordos-board.db
`+store)
	write(t, directory, "secrets.yaml", credentials)
	return directory
}

// write puts one of a board's files in place.
func write(t *testing.T, directory, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(directory, name), []byte(content), 0o600); err != nil {
		t.Fatalf("writing %s: %v", name, err)
	}
}

func TestOpeningABoardAppliesItsSchemasAndServes(t *testing.T) {
	directory := working(t)
	board, err := open(t.Context(), directory)
	if err != nil {
		t.Fatalf("opening the board: %v", err)
	}
	defer board.Close()

	// A new installation has no administrator, and a process to start work in.
	if has, err := board.accounts.HasAdministrator(t.Context()); err != nil || has {
		t.Errorf("a new board reports an administrator: %v, %t", err, has)
	}
	current, err := board.configuration.Read(t.Context())
	if err != nil {
		t.Fatalf("reading the configuration: %v", err)
	}
	if _, ok := current.Process.Initial(); !ok {
		t.Error("a new board has no state to start work in")
	}

	server, err := board.server(directory, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("building the server: %v", err)
	}
	answering := httptest.NewServer(server)
	defer answering.Close()

	answered, err := answering.Client().Get(answering.URL + "/api/v1/health")
	if err != nil {
		t.Fatalf("reading the health check: %v", err)
	}
	defer answered.Body.Close()
	if answered.StatusCode != http.StatusOK {
		t.Fatalf("the health check answered %d", answered.StatusCode)
	}
	var health struct {
		Serving    bool              `json:"serving"`
		Components map[string]string `json:"components"`
	}
	if err := json.NewDecoder(answered.Body).Decode(&health); err != nil {
		t.Fatalf("reading the health check: %v", err)
	}
	if !health.Serving || health.Components["database"] != "ok" || health.Components["store"] != "ok" {
		t.Errorf("the board reports %+v", health)
	}
}

// The administrator command is how an installation gets its first account, and
// how it gets one back. It works against the board's own database.
func TestRecoveringAnAdministratorFromTheServer(t *testing.T) {
	directory := working(t)
	board, err := open(t.Context(), directory)
	if err != nil {
		t.Fatalf("opening the board: %v", err)
	}
	if err := board.accounts.RecoverAdministrator(t.Context(), "ana", "a long enough password", time.Now()); err != nil {
		t.Fatalf("creating the first administrator: %v", err)
	}
	if err := board.Close(); err != nil {
		t.Fatalf("closing the board: %v", err)
	}

	// Reopening finds what the first opening wrote, and applies no migration
	// twice.
	reopened, err := open(t.Context(), directory)
	if err != nil {
		t.Fatalf("reopening the board: %v", err)
	}
	defer reopened.Close()
	if has, err := reopened.accounts.HasAdministrator(t.Context()); err != nil || !has {
		t.Errorf("the administrator did not survive a restart: %v, %t", err, has)
	}
	if _, err := reopened.accounts.Login(t.Context(), "ana", "a long enough password", time.Now()); err != nil {
		t.Errorf("signing in after a restart: %v", err)
	}
}

func TestABoardWithBrokenFilesDoesNotStart(t *testing.T) {
	directory := t.TempDir()
	if _, err := open(t.Context(), directory); err == nil {
		t.Error("a directory with no configuration opened")
	}
	write(t, directory, "config.yaml", "listen: 127.0.0.1:0\napi-url: not-an-origin\n")
	write(t, directory, "secrets.yaml", "store:\n")
	_, err := open(t.Context(), directory)
	if err == nil {
		t.Fatal("a board with an invalid configuration opened")
	}
	if !strings.Contains(err.Error(), "api-url") {
		t.Errorf("error does not mention api-url: %v", err)
	}
}

// Reloading a client-side route should serve the interface entry page.
func TestTheInterfaceIsServedBesideTheAPI(t *testing.T) {
	directory := working(t)
	built := filepath.Join(directory, "interface")
	if err := os.MkdirAll(filepath.Join(built, "assets"), 0o755); err != nil {
		t.Fatalf("preparing the built interface: %v", err)
	}
	write(t, built, "index.html", "<!doctype html><title>ordos-board</title>")
	if err := os.WriteFile(filepath.Join(built, "assets", "app.js"), []byte("// built"), 0o600); err != nil {
		t.Fatalf("writing the built asset: %v", err)
	}
	config, err := os.ReadFile(filepath.Join(directory, "config.yaml"))
	if err != nil {
		t.Fatalf("reading the configuration: %v", err)
	}
	write(t, directory, "config.yaml", string(config)+"interface: interface\n")
	board, err := open(t.Context(), directory)
	if err != nil {
		t.Fatalf("opening the board: %v", err)
	}
	defer board.Close()
	server, err := board.server(directory, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("building the server: %v", err)
	}
	answering := httptest.NewServer(server)
	defer answering.Close()

	for name, one := range map[string]struct{ path, want string }{
		"the entry page":    {"/", "ordos-board"},
		"a page of its own": {"/roadmap", "ordos-board"},
		"a built asset":     {"/assets/app.js", "// built"},
	} {
		answered, err := answering.Client().Get(answering.URL + one.path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		body, _ := io.ReadAll(answered.Body)
		answered.Body.Close()
		if answered.StatusCode != http.StatusOK || !strings.Contains(string(body), one.want) {
			t.Errorf("%s answered %d %q", name, answered.StatusCode, string(body))
		}
	}
	// Unknown API routes must still return a JSON error.
	answered, err := answering.Client().Get(answering.URL + "/api/v1/nothing")
	if err != nil {
		t.Fatalf("reading a missing route: %v", err)
	}
	defer answered.Body.Close()
	body, _ := io.ReadAll(answered.Body)
	if answered.StatusCode != http.StatusNotFound || !strings.Contains(string(body), "NOT_FOUND") {
		t.Errorf("a missing route answered %d %q", answered.StatusCode, string(body))
	}
}

// First startup generates an outgoing credential; only its public half is reported.
func TestTheBoardsOwnCredentialStaysOnTheServer(t *testing.T) {
	directory := working(t)
	board, err := open(t.Context(), directory)
	if err != nil {
		t.Fatal(err)
	}
	defer board.Close()
	public, err := board.signing.Public(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if public.Account != "ordos-board" || public.KeyID == "" || !strings.Contains(public.PublicKey, "PUBLIC KEY") || strings.Contains(public.PublicKey, "PRIVATE") {
		t.Fatal("invalid public signing metadata")
	}
}

func TestRestoredDatabaseRequiresItsOriginalEncryptionKey(t *testing.T) {
	directory := working(t)
	first, err := open(t.Context(), directory)
	if err != nil {
		t.Fatal(err)
	}
	public, err := first.signing.Public(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "data", ".encryption-key")
	key, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if restored, err := open(t.Context(), directory); err == nil {
		restored.Close()
		t.Fatal("opened encrypted data without its key")
	} else if !strings.Contains(err.Error(), "restore the matching") {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("created a replacement key: %v", err)
	}
	if err := os.WriteFile(path, key, 0600); err != nil {
		t.Fatal(err)
	}
	restored, err := open(t.Context(), directory)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	after, err := restored.signing.Public(t.Context())
	if err != nil || after != public {
		t.Fatalf("restoration changed signing credentials: %v", err)
	}
}

func TestRecoverAdminRequiresAnExistingDatabase(t *testing.T) {
	directory := working(t)
	t.Chdir(directory)
	credentials, err := os.ReadFile(filepath.Join(directory, "secrets.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, directory, "secrets.yaml", "initial-password: replacement-password\n"+string(credentials))
	recoverAdmin := func() error { return run([]string{"recover-admin", "ana"}) }
	if err := recoverAdmin(); err == nil {
		t.Error("recovery created an installation")
	}
	for _, p := range []string{"data/ordos-board.db", "data/.encryption-key"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("recovery created %s", p)
		}
	}
	b, err := open(t.Context(), directory)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.accounts.InitializeAdministrator(t.Context(), "ana", "original-password"); err != nil {
		t.Fatal(err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if err := recoverAdmin(); err != nil {
		t.Fatal(err)
	}
	b, err = open(t.Context(), directory)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if _, err := b.accounts.Login(t.Context(), "ana", "replacement-password", time.Now()); err != nil {
		t.Fatal(err)
	}
}
