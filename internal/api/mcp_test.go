//go:build integration

package api_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"code.kilantis.com/ordos-board/internal/access"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpTransport struct{ token, origin string }

func TestMCPReportsAuthenticationStorageFailure(t *testing.T) {
	b := serve(t)
	program := b.program(t, "reader", access.RoleReader)
	if err := b.database.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, b.server.URL+"/mcp", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+program.token)
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusInternalServerError {
		t.Fatalf("authentication storage failure: %d %s", response.StatusCode, body)
	}
	if response.Header.Get("WWW-Authenticate") != "" {
		t.Fatal("storage failure requested a new credential")
	}
	var failure struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(body, &failure); err != nil || failure.Code != "INTERNAL" {
		t.Fatalf("expected structured internal error, got %s (%v)", body, err)
	}
	if strings.Contains(string(body), "database is closed") {
		t.Fatalf("internal diagnostic exposed: %s", body)
	}
}

func (t mcpTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Header = request.Header.Clone()
	clone.Header.Set("Authorization", "Bearer "+t.token)
	if t.origin != "" {
		clone.Header.Set("Origin", t.origin)
	}
	return http.DefaultTransport.RoundTrip(clone)
}
func mcpSession(t *testing.T, b *board, token string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: b.server.URL + "/mcp", HTTPClient: &http.Client{Transport: mcpTransport{token: token}}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return session
}
func TestMCPUsesServiceIdentityAndHTTPPermissions(t *testing.T) {
	b := serve(t)
	program := b.program(t, "reader", access.RoleReader)
	session := mcpSession(t, b, program.token)
	tools, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tool := range tools.Tools {
		names[tool.Name] = true
	}
	for _, name := range []string{"create_object", "get_object"} {
		if names[name] {
			t.Errorf("binary HTTP operation %s advertised as an MCP tool", name)
		}
	}
	for _, name := range []string{"list_intents", "get_intent", "file_proof", "list_objects", "get_object_metadata"} {
		if !names[name] {
			t.Fatalf("missing %s; tools=%v", name, names)
		}
	}
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_intents", Arguments: map[string]any{"query": map[string]any{"limit": 1}}})
	if err != nil || result.IsError {
		t.Fatalf("list: %+v %v", result, err)
	}
	result, err = session.CallTool(t.Context(), &mcp.CallToolParams{Name: "create_intent", Arguments: map[string]any{"body": map[string]any{"title": "No permission"}}})
	if err != nil || !result.IsError {
		t.Fatalf("write permission bypass: %+v %v", result, err)
	}
	result, err = session.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_intent", Arguments: map[string]any{"path": map[string]any{"intent": "../settings"}}})
	if err != nil || !result.IsError {
		t.Fatalf("path injection accepted: %+v %v", result, err)
	}
	if err := b.accounts.DeleteKey(t.Context(), "reader", "key"); err != nil {
		t.Fatal(err)
	}
	if _, err := session.ListTools(t.Context(), nil); err == nil {
		t.Fatal("revoked key retained MCP access")
	}
}
func TestMCPRefusesAnonymousAndForeignOrigin(t *testing.T) {
	b := serve(t)
	program := b.program(t, "reader", access.RoleReader)
	for _, test := range []struct {
		token, origin string
		want          int
	}{{"", "", 401}, {program.token, "https://elsewhere.example", 403}} {
		req, err := http.NewRequest("POST", b.server.URL+"/mcp", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", test.origin)
		req.Header.Set("Authorization", "Bearer "+test.token)
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != test.want {
			t.Fatalf("status=%d want=%d", response.StatusCode, test.want)
		}
	}
}

func TestMCPWritesUseHTTPValidationAndPersistence(t *testing.T) {
	b := serve(t)
	program := b.program(t, "writer", access.RoleIntegration)
	session := mcpSession(t, b, program.token)
	call := func(name string, args map[string]any, wantError bool) string {
		t.Helper()
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		text := result.Content[0].(*mcp.TextContent).Text
		if result.IsError != wantError {
			t.Fatalf("%s error=%v: %s", name, result.IsError, text)
		}
		return text
	}
	call("create_intent", map[string]any{"body": map[string]any{"title": "From MCP"}}, false)
	if result := call("get_intent", map[string]any{"path": map[string]string{"intent": "ORD-1"}}, false); !strings.Contains(result, "From MCP") {
		t.Fatal(result)
	}
	call("create_intent", map[string]any{"body": map[string]any{"title": ""}}, true)
	call("get_intent", map[string]any{"path": map[string]string{"intent": "ORD-2"}}, true)
	args := map[string]any{"path": map[string]string{"intent": "ORD-1"}, "body": json.RawMessage(recording("ORD-1", 1, "9f2c1a")), "header": map[string]string{"Idempotency-Key": "mcp-proof"}}
	first := call("file_proof", args, false)
	second := call("file_proof", args, false)
	var one, two struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(first), &one); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(second), &two); err != nil {
		t.Fatal(err)
	}
	if one.ID == "" || one.ID != two.ID {
		t.Fatalf("proof replay created another proof: %s / %s", first, second)
	}

}

// A tool sends the version it read as a header.
func TestMCPChangesWebhooksAtTheVersionRead(t *testing.T) {
	b := serve(t)
	admin := b.account(t, "admin", access.RoleAdmin)
	session := mcpSession(t, b, b.program(t, "bot", access.RoleAdmin).token)
	const hook = `{"id":"hook","name":"Hook","enabled":false,"trigger":"intent.created","method":"POST","endpoint":"https://hooks.example.com/%s","authentication":"none","body":""}`
	var created struct{ ETag string }
	admin.send(t, request{method: http.MethodPost, path: "/webhooks", raw: fmt.Appendf(nil, hook, "first")}).into(t, &created)
	call := func(name, etag, body string) (string, bool) {
		t.Helper()
		args := map[string]any{"path": map[string]any{"webhook": "hook"}}
		if etag != "" {
			args["header"] = map[string]any{"If-Match": etag}
		}
		if body != "" {
			args["body"] = json.RawMessage(body)
		}
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return result.Content[0].(*mcp.TextContent).Text, result.IsError
	}

	text, failed := call("update_webhook", created.ETag, fmt.Sprintf(hook, "second"))
	if failed || !strings.Contains(text, "/second") {
		t.Fatalf("update at the version read: %s", text)
	}
	if text, failed := call("delete_webhook", created.ETag, ""); !failed {
		t.Fatalf("a deletion at the replaced version was accepted: %s", text)
	}
	var current struct{ ETag string }
	admin.send(t, request{method: http.MethodGet, path: "/webhooks/hook"}).into(t, &current)
	if text, failed := call("delete_webhook", current.ETag, ""); failed {
		t.Fatalf("deletion at the version read: %s", text)
	}
}
