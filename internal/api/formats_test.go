//go:build integration

package api_test

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"code.kilantis.com/ordos-board/internal/access"
)

func TestStructuredDocumentsRoundTrip(t *testing.T) {
	board := serve(t)
	agent := board.program(t, "ordos", access.RoleIntegration)
	intent, err := os.ReadFile("../../docs/formats/intent.example.json")
	if err != nil {
		t.Fatal(err)
	}
	written := agent.send(t, request{method: http.MethodPost, path: "/intents", raw: intent})
	mustStatus(t, written, http.StatusCreated, "write intent example")
	var one struct {
		ID       string   `json:"id"`
		Criteria []string `json:"criteria"`
	}
	written.into(t, &one)
	if len(one.Criteria) != 2 {
		t.Fatalf("localized criteria title lost criteria: %+v", one)
	}
	document, err := os.ReadFile("../../docs/formats/proof.example.json")
	if err != nil {
		t.Fatal(err)
	}
	// Use the assigned intent ID in the proof example.
	var recording map[string]any
	if err := json.Unmarshal(document, &recording); err != nil {
		t.Fatal(err)
	}
	recording["id"] = one.ID
	retargeted, err := json.Marshal(recording)
	if err != nil {
		t.Fatal(err)
	}
	answer := agent.send(t, request{method: http.MethodPut, path: "/intents/" + one.ID + "/proof", raw: retargeted})
	mustStatus(t, answer, http.StatusCreated, "write proof example without code version or run")
	var created struct {
		ID      string `json:"id"`
		Verdict string `json:"verdict"`
	}
	answer.into(t, &created)
	if created.Verdict != "passed" {
		t.Fatalf("expected refusal affected verdict: %s", created.Verdict)
	}
	reader := board.account(t, "reader", access.RoleReader)
	read := reader.get(t, "/intents/"+one.ID+"/proof")
	mustStatus(t, read, http.StatusOK, "read proof example")
	var stored struct {
		Document json.RawMessage `json:"document"`
	}
	read.into(t, &stored)
	var before, after any
	json.Unmarshal(retargeted, &before)
	json.Unmarshal(stored.Document, &after)
	b, _ := json.Marshal(before)
	a, _ := json.Marshal(after)
	if string(b) != string(a) {
		t.Fatalf("proof changed during storage: got %s; want %s", a, b)
	}
}

func TestProofPreviewPermissionsAndMediaTypes(t *testing.T) {
	board := serve(t)
	admin := board.account(t, "admin", access.RoleAdmin)
	for _, kind := range []string{"image/png", "text/html", "image/svg+xml"} {
		upload := admin.send(t, request{method: http.MethodPost, path: "/objects", raw: []byte("test content"), headers: map[string]string{"X-File-Name": "capture", "Content-Type": kind}})
		mustStatus(t, upload, http.StatusCreated, "upload capture")
		var file struct {
			ID string `json:"id"`
		}
		upload.into(t, &file)
		path := "/objects/" + file.ID + "?preview=true"
		preview := admin.get(t, path)
		mustStatus(t, preview, http.StatusOK, "read preview")
		want := "attachment"
		if kind == "image/png" {
			want = "inline"
		}
		if !strings.HasPrefix(preview.header.Get("Content-Disposition"), want) {
			t.Fatalf("%s disposition: %s", kind, preview.header.Get("Content-Disposition"))
		}
		denied := board.request(t, nil, request{method: http.MethodGet, path: path})
		if denied.status == http.StatusOK {
			t.Fatal("public preview bypassed file authentication")
		}
	}
}

func TestProofRejectsMalformedDisplayFields(t *testing.T) {
	board := serve(t)
	agent := board.program(t, "ordos", access.RoleIntegration)
	agent.intent(t, "ORD-1", "Display validation")
	source, err := os.ReadFile("../../docs/formats/proof.example.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"body", "test", "criteria", "criterion", "reason"} {
		t.Run(field, func(t *testing.T) {
			var document map[string]any
			if err := json.Unmarshal(source, &document); err != nil {
				t.Fatal(err)
			}
			document["id"] = "ORD-1"
			sections := document["sections"].([]any)
			scenario := sections[1].(map[string]any)["scenarios"].([]any)[0].(map[string]any)
			switch field {
			case "body":
				sections[0].(map[string]any)["body"] = map[string]any{"text": "wrong shape"}
			case "test":
				scenario["test"] = map[string]any{"name": "wrong shape"}
			case "criteria":
				scenario["criteria"] = "text"
			case "criterion":
				scenario["criteria"] = []any{map[string]any{"text": "wrong shape"}}
			case "reason":
				sections[2].(map[string]any)["data"].([]any)[0].(map[string]any)["reason"] = map[string]any{"text": "wrong shape"}
			}
			result := agent.send(t, request{method: http.MethodPut, path: "/intents/ORD-1/proof", body: document})
			mustStatus(t, result, http.StatusBadRequest, "reject incorrectly typed "+field)
			if result.failure(t).Code != "INVALID_ARGUMENT" {
				t.Fatal(result.raw)
			}
		})
	}
}
