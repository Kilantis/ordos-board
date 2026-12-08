package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRecoveringClearsResponseRepresentationHeaders(t *testing.T) {
	headers := map[string]string{
		"Content-Length": "1", "Content-Disposition": `attachment; filename="secret.txt"`,
		"Content-Encoding": "gzip", "ETag": `"old"`, "Cache-Control": "max-age=3600",
		"Last-Modified": "Mon, 02 Jan 2006 15:04:05 GMT", "Content-Range": "bytes 0-0/10",
	}
	handler := recovering(slog.New(slog.DiscardHandler))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for name, value := range headers {
			w.Header().Set(name, value)
		}
		panic("failed to open response body")
	}))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/download", nil))
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status: %d", response.Code)
	}
	for name := range headers {
		if got := response.Header().Get(name); got != "" {
			t.Errorf("stale %s: %q", name, got)
		}
	}
	if got := response.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("content type: %q", got)
	}
	var failure Failure
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil || failure.Code != Internal {
		t.Fatalf("failure: %+v %v", failure, err)
	}
}

func TestRecoveringAbortsAStartedResponse(t *testing.T) {
	handler := recovering(slog.New(slog.DiscardHandler))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="report.txt"`)
		w.Write([]byte("partial-bytes"))
		panic("failed while streaming")
	}))
	response := httptest.NewRecorder()
	defer func() {
		if recovered := recover(); recovered != http.ErrAbortHandler {
			t.Fatalf("recovered %v, want http.ErrAbortHandler", recovered)
		}
		if body := response.Body.String(); body != "partial-bytes" {
			t.Errorf("an error was appended to the started body: %q", body)
		}
	}()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/download", nil))
	t.Fatal("a panic after the response started was answered")
}

func TestRecoveringAbortsAFlushedResponse(t *testing.T) {
	handler := recovering(slog.New(slog.DiscardHandler))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Fatal(err)
		}
		panic("failed after flushing headers")
	}))
	response := httptest.NewRecorder()
	defer func() {
		if recovered := recover(); recovered != http.ErrAbortHandler {
			t.Errorf("recovered %v, want http.ErrAbortHandler", recovered)
		}
		if response.Body.Len() != 0 {
			t.Errorf("error appended after flush: %s", response.Body.String())
		}
	}()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/download", nil))
}
