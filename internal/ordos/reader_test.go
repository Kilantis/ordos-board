//go:build integration

package ordos_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"code.kilantis.com/ordos-board/internal/calls"
	"code.kilantis.com/ordos-board/internal/ordos"
)

// asService is the board's service account, its token addressed to ordos.
var asService = ordos.Identity{Mode: calls.AsService}

// tokens counts the tokens issued and names each by its number.
func tokens(issued *atomic.Int32) ordos.TokenSource {
	return func(context.Context, calls.Authentication, string) (string, error) {
		return fmt.Sprintf("token-%d", issued.Add(1)), nil
	}
}

func TestActiveRunsReadIntentsOnlyAndReuseTheToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if r.Header.Get("Authorization") != "Bearer token-1" || query.Get("elementType") != "intent" ||
			strings.Join(query["state"], ",") != "queued,running,paused" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"items": [
			{"type": "intent", "id": "ord-1", "active": [{"id": "run-1", "workflow": "coding", "state": "running", "since": "2026-12-01T10:00:00Z"}]},
			{"type": "issue", "id": "ord-1", "active": [{"id": "run-2", "workflow": "coding", "state": "running", "since": "2026-12-01T10:00:00Z"}]}
		]}`))
	}))
	t.Cleanup(server.Close)
	var issued atomic.Int32
	reader := ordos.NewReader(tokens(&issued), nil)

	for range 2 {
		active, err := reader.ActiveRuns(t.Context(), server.URL, asService)
		if err != nil {
			t.Fatalf("reading the active runs: %v", err)
		}
		if len(active.Runs) != 1 || active.Runs[0].ID != "run-1" || active.Runs[0].Element != "ord-1" || active.Truncated {
			t.Fatalf("the active runs are %+v", active)
		}
	}
	if issued.Load() != 1 {
		t.Errorf("%d tokens were obtained for two readings, want one", issued.Load())
	}
}

func TestActiveRunsReplaceARefusedTokenOnce(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token-2" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"items": []}`))
	}))
	t.Cleanup(server.Close)
	var issued atomic.Int32
	if _, err := ordos.NewReader(tokens(&issued), nil).ActiveRuns(t.Context(), server.URL, asService); err != nil {
		t.Fatalf("a refused token was not replaced: %v", err)
	}

	var again atomic.Int32
	always := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(always.Close)
	_, err := ordos.NewReader(tokens(&again), nil).ActiveRuns(t.Context(), always.URL, asService)
	var unavailable *ordos.Unavailable
	if !errors.As(err, &unavailable) || again.Load() != 2 {
		t.Errorf("an ordos refusing every token gave %v after %d tokens", err, again.Load())
	}
}

func TestActiveRunsFollowPagesWithinABound(t *testing.T) {
	var pages atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := pages.Add(1)
		if n > 1 && r.URL.Query().Get("cursor") != fmt.Sprintf("c%d", n-1) {
			http.Error(w, "unexpected cursor", http.StatusBadRequest)
			return
		}
		fmt.Fprintf(w, `{"items": [{"type": "intent", "id": "ord-%d", "active": [{"id": "run-%d", "workflow": "w", "state": "queued", "since": "2026-12-01T10:00:00Z"}]}], "next": "c%d"}`, n, n, n)
	}))
	t.Cleanup(server.Close)
	var issued atomic.Int32
	active, err := ordos.NewReader(tokens(&issued), nil).ActiveRuns(t.Context(), server.URL, asService)
	if err != nil {
		t.Fatalf("reading the active runs: %v", err)
	}
	if !active.Truncated || len(active.Runs) != int(pages.Load()) || pages.Load() < 2 {
		t.Errorf("after %d pages, the reading is %+v", pages.Load(), active)
	}
}

func TestActiveRunsExplainFailuresWithoutQuotingOrdos(t *testing.T) {
	var issued atomic.Int32
	reader := ordos.NewReader(tokens(&issued), nil)
	if _, err := reader.ActiveRuns(t.Context(), "", asService); !errors.Is(err, ordos.ErrNotConfigured) {
		t.Errorf("without an address, the error is %v", err)
	}
	for status, body := range map[int]string{
		http.StatusForbidden:           "secret detail",
		http.StatusNotFound:            "secret detail",
		http.StatusInternalServerError: "secret detail",
		http.StatusOK:                  "secret detail, not JSON",
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		_, err := reader.ActiveRuns(t.Context(), server.URL, asService)
		server.Close()
		var unavailable *ordos.Unavailable
		if !errors.As(err, &unavailable) || strings.Contains(err.Error(), "secret") {
			t.Errorf("status %d gave %v", status, err)
		}
	}

	failing := ordos.NewReader(func(context.Context, calls.Authentication, string) (string, error) {
		return "", errors.New("the audience refused the assertion")
	}, nil)
	var unavailable *ordos.Unavailable
	if _, err := failing.ActiveRuns(t.Context(), "https://ordos.example.net", asService); !errors.As(err, &unavailable) {
		t.Errorf("a failed token exchange gave %v", err)
	}
}

func TestActiveRunsPresentTheBoardsFederationToken(t *testing.T) {
	var asked []string
	reader := ordos.NewReader(func(_ context.Context, mode calls.Authentication, audience string) (string, error) {
		asked = append(asked, string(mode)+" "+audience)
		return "board-signed", nil
	}, nil)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(server.Close)

	federated := ordos.Identity{Mode: calls.AsFederation, Audience: "https://ordos.example.net"}
	_, err := reader.ActiveRuns(t.Context(), server.URL, federated)
	if err == nil || !strings.Contains(err.Error(), "federation") {
		t.Errorf("an ordos refusing the federation token gave %v", err)
	}
	if len(asked) != 2 || asked[0] != "federation https://ordos.example.net" {
		t.Errorf("the tokens asked for are %q", asked)
	}

	if _, err := reader.ActiveRuns(t.Context(), server.URL+"/", asService); err == nil {
		t.Fatal("an ordos refusing every token was read")
	}
	if last := asked[len(asked)-1]; last != "service "+server.URL {
		t.Errorf("a service token was addressed as %q, want the ordos address", last)
	}
}
