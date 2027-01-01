//go:build integration

package storage_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"code.kilantis.com/ordos-board/internal/storage"
	"code.kilantis.com/ordos-board/internal/storage/storetest"
)

// settingsAt returns valid settings for another server than the test bucket.
func settingsAt(t *testing.T, endpoint string) storage.S3 {
	t.Helper()
	settings := storetest.Start(t).Settings()
	settings.Endpoint = endpoint
	return settings
}

func openAt(t *testing.T, endpoint string) *storage.Store {
	t.Helper()
	store, err := storage.Open(t.Context(), settingsAt(t, endpoint))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestBucketResponseParsingHidesSecrets(t *testing.T) {
	const secret = "private-response-secret"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			if strings.Trim(r.URL.Path, "/") != storetest.Start(t).Settings().Bucket {
				w.WriteHeader(http.StatusNotFound)
			}
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		io.WriteString(w, `<ListBucketResult><Contents><Key>artifact/one</Key><LastModified>`+secret+`</LastModified></Contents></ListBucketResult>`)
	}))
	defer server.Close()
	store := openAt(t, server.URL)
	for _, paged := range []bool{false, true} {
		var err error
		if paged {
			_, _, err = store.Files().ListPage(t.Context(), "artifact", "", 2)
		} else {
			_, err = store.Files().List(t.Context(), "artifact")
		}
		if err == nil {
			t.Fatal("accepted invalid response metadata")
		}
		assertNoStorageDetails(t, "parsing response", err, []string{secret, server.URL})
	}
}

func TestBucketMultipartAbortHidesSecretsAndPreservesInputFailure(t *testing.T) {
	backend := storetest.Start(t)
	const secret = "private-abort-secret"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete && r.URL.Query().Has("uploadId") {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `<Error><Message>`+secret+`</Message></Error>`)
			return
		}
		backend.ServeHTTP(w, r)
	}))
	defer server.Close()
	store := openAt(t, server.URL)
	err := store.Files().Write(t.Context(), "artifact", failingReader{}, -1)
	if !errors.Is(err, errInputFailure) || !strings.Contains(err.Error(), errInputFailure.Error()) {
		t.Fatalf("lost caller input failure: %v", err)
	}
	assertNoStorageDetails(t, "aborting upload", err, []string{secret, server.URL})
}

func TestBucketStartupHidesResponseSecrets(t *testing.T) {
	const secret = "private-startup-secret"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("x-minio-error-desc", secret)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	_, err := storage.Open(t.Context(), settingsAt(t, server.URL))
	if err == nil {
		t.Fatal("accepted forbidden bucket")
	}
	assertNoStorageDetails(t, "opening bucket", err, []string{secret})
}

func TestBucketStartupReportsTheNetworkCause(t *testing.T) {
	untrusted := httptest.NewTLSServer(http.NotFoundHandler())
	defer untrusted.Close()
	plain := httptest.NewServer(http.NotFoundHandler())
	defer plain.Close()
	for _, tc := range []struct{ name, endpoint, cause string }{
		{"untrusted certificate", untrusted.URL, "certificate signed by unknown authority"},
		{"https endpoint answering http", strings.Replace(plain.URL, "http://", "https://", 1), "server gave HTTP response to HTTPS client"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := storage.Open(t.Context(), settingsAt(t, tc.endpoint))
			if err == nil || !strings.Contains(err.Error(), tc.cause) {
				t.Fatalf("startup error = %v, want the cause %q", err, tc.cause)
			}
			if strings.Contains(err.Error(), "?") || strings.Contains(err.Error(), `"https://`) {
				t.Errorf("startup error quotes the request URL: %v", err)
			}
		})
	}
}

func TestBucketStartupHidesMalformedRedirectSecrets(t *testing.T) {
	const secret = "private-reflected-token"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "http://%invalid/"+secret)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	_, err := storage.Open(t.Context(), settingsAt(t, server.URL))
	if err == nil {
		t.Fatal("accepted a malformed redirect")
	}
	assertNoStorageDetails(t, "opening bucket", err, []string{secret})
}
