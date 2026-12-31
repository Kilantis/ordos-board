//go:build integration

package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRemoteDoesNotFollowCredentialRedirects(t *testing.T) {
	for _, status := range []int{http.StatusFound, http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var received atomic.Int64
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				received.Add(1)
				io.Copy(io.Discard, r.Body)
				w.Write([]byte(`{}`))
			}))
			defer target.Close()
			source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", target.URL)
				w.WriteHeader(status)
			}))
			defer source.Close()
			c := &remoteClient{server: source.URL, http: source.Client(), credential: storedCredential{Kind: credentialSession, Token: "secret", CSRF: "csrf-secret"}}
			want := "the server redirected to " + target.URL
			if err := c.call(t.Context(), http.MethodPost, "/auth/password", nil, map[string]string{"next": "password-secret"}, nil); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("redirect: %v, want an error naming the target", err)
			}
			if _, _, _, err := signIn(t.Context(), c, "user", "password-secret"); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("redirected login: %v, want an error naming the target", err)
			}
			if received.Load() != 0 {
				t.Fatalf("credential requests reached redirect target: %d", received.Load())
			}
		})
	}
}

func TestSaveCredentialReplacesWithPrivateFile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := saveCredential(storedCredential{Token: "old"}); err != nil {
		t.Fatal(err)
	}
	path, err := credentialsFile()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if err := saveCredential(storedCredential{Token: "new"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("credential permissions: %o", info.Mode().Perm())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var credential storedCredential
	if err := json.Unmarshal(raw, &credential); err != nil || credential.Token != "new" {
		t.Fatalf("credential: %+v %v", credential, err)
	}
}

func TestLoginRejectsPathsBeforeSendingPassword(t *testing.T) {
	var requests atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1); w.WriteHeader(http.StatusBadRequest) }))
	defer srv.Close()
	for _, suffix := range []string{"/token-in-path", "?token=hidden", "#part"} {
		err := loginCommand(t.Context(), io.Discard, []string{srv.URL + suffix, "--account", "sam", "--password", "example-only"})
		if err == nil || strings.Contains(err.Error(), "hidden") {
			t.Errorf("login error: %v", err)
		}
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("password sent %d times", n)
	}
}
