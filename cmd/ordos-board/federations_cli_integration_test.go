//go:build integration

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFederationEditsReplaceTheVersionTheyRead(t *testing.T) {
	var replaced struct {
		ifMatch string
		body    federationWire
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			w.Header().Set("ETag", `"read"`)
			json.NewEncoder(w).Encode(federationWire{ID: "external", Issuer: "https://trusted.example", Audiences: []string{"board"}, Subject: subjectWire{Value: "{{sub}}"}, Enabled: true})
		case http.MethodPut:
			replaced.ifMatch = r.Header.Get("If-Match")
			if err := json.NewDecoder(r.Body).Decode(&replaced.body); err != nil {
				t.Error(err)
			}
			io.WriteString(w, `{}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	c := &remoteClient{server: server.URL, http: server.Client(), credential: storedCredential{Kind: credentialToken, Token: "token"}}
	var output bytes.Buffer
	if err := federationSetEnabled(false)(t.Context(), c, &output, []string{"external"}); err != nil {
		t.Fatal(err)
	}
	if replaced.ifMatch != `"read"` || replaced.body.Enabled || replaced.body.ID != "external" {
		t.Fatalf("replacement: If-Match %q, body %+v", replaced.ifMatch, replaced.body)
	}
}
