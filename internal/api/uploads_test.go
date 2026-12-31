//go:build integration

package api_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestUploadUsesRuntimeLimitForChunkedBodies(t *testing.T) {
	board := serve(t)
	user := board.account(t, "uploader", "admin")
	config := editable(settings(t, user))
	config["uploadLimit"] = 4
	mustStatus(t, user.send(t, request{method: http.MethodPut, path: "/settings", body: config}), http.StatusOK, "set upload limit")
	for _, text := range []string{"abcd", "abcde"} {
		body := io.NopCloser(strings.NewReader(text))
		req, err := http.NewRequest(http.MethodPost, board.server.URL+"/api/v1/objects", body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-File-Name", "test.txt")
		req.Header.Set("Content-Type", "text/plain")
		req.Header.Set("Origin", origin)
		req.Header.Set("X-CSRF-Token", user.csrf)
		req.AddCookie(&http.Cookie{Name: "__Host-ordos-board-session", Value: user.session})
		response, err := board.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		result, _ := io.ReadAll(response.Body)
		response.Body.Close()
		want := http.StatusCreated
		if len(text) > 4 {
			want = http.StatusBadRequest
		}
		if response.StatusCode != want {
			t.Fatalf("upload %q: %d %s, want %d", text, response.StatusCode, result, want)
		}
	}
}

func TestUploadRefusesInvalidFileNames(t *testing.T) {
	board := serve(t)
	user := board.account(t, "uploader", "admin")
	for _, name := range []string{`bad\name.txt`, strings.Repeat("é", 128)} {
		response := user.send(t, request{method: http.MethodPost, path: "/objects", raw: []byte("hello"), headers: map[string]string{"X-File-Name": name}})
		mustStatus(t, response, http.StatusBadRequest, "reject the file name "+name)
	}
}

func TestIntegrationUploadsScreenshotsButCannotDeleteFiles(t *testing.T) {
	board := serve(t)
	ordos := board.program(t, "ordos", "integration")
	uploaded := ordos.send(t, request{method: http.MethodPost, path: "/objects", raw: []byte("screenshot"),
		headers: map[string]string{"X-File-Name": "week.png", "Content-Type": "image/png"}})
	mustStatus(t, uploaded, http.StatusCreated, "ordos uploading a screenshot")
	var file struct {
		ID string `json:"id"`
	}
	uploaded.into(t, &file)
	mustStatus(t, board.account(t, "reader", "reader").get(t, "/objects/"+file.ID+"?preview=true"),
		http.StatusOK, "a reader opening the screenshot")
	mustStatus(t, ordos.send(t, request{method: http.MethodDelete, path: "/objects/" + file.ID}),
		http.StatusForbidden, "ordos deleting the screenshot")
}
