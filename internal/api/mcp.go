package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"code.kilantis.com/ordos-board/internal/access"
	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP tools are derived from the same JSON operations as HTTP. Dispatching
// through the router preserves validation, permissions and parent-resource checks.
func (s *Server) mountMCP() error {
	server := mcp.NewServer(&mcp.Implementation{Name: "ordos-board", Version: Version}, nil)
	// Convert shared definitions once; each tool includes only the ones it uses.
	encoded, err := json.Marshal(s.api.OpenAPI().Components.Schemas.Map())
	if err != nil {
		return err
	}
	encoded = bytes.ReplaceAll(encoded, []byte("#/components/schemas/"), []byte("#/$defs/"))
	var definitions map[string]any
	if err := json.Unmarshal(encoded, &definitions); err != nil {
		return err
	}
	for path, item := range s.api.OpenAPI().Paths {
		prefix := strings.Split(strings.TrimPrefix(path, routes+"/"), "/")[0]
		prefix, _, _ = strings.Cut(prefix, ":")
		switch prefix {
		case "intents", "topics", "process", "runs", "notifications", "settings", "webhooks", "objects":
		default:
			continue
		}
		for method, op := range map[string]*huma.Operation{"GET": item.Get, "POST": item.Post, "PUT": item.Put, "PATCH": item.Patch, "DELETE": item.Delete} {
			if op == nil {
				continue
			}
			// Streaming uploads and downloads bypass Huma’s JSON body schemas.
			if op.OperationID == "create-object" || op.OperationID == "get-object" {
				continue
			}
			if op.RequestBody != nil && op.RequestBody.Content["application/json"] == nil && op.OperationID != "file-proof" {
				continue
			}
			binary := false
			for status, response := range op.Responses {
				if strings.HasPrefix(status, "2") && response != nil {
					for content := range response.Content {
						if content != "application/json" {
							binary = true
						}
					}
				}
			}
			if binary {
				continue
			}
			schema, err := mcpSchema(op, definitions)
			if err != nil {
				return err
			}
			server.AddTool(&mcp.Tool{Name: strings.ReplaceAll(op.OperationID, "-", "_"), Description: op.Summary + " " + op.Description, InputSchema: schema}, func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return s.callMCP(ctx, request, method, path, op)
			})
		}
	}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, MaxRequestBodyBytes: 2 << 20, Logger: s.options.Log})
	s.router.Handle("/mcp", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if origin := r.Header.Get("Origin"); origin != "" && s.options.Guard.CheckOrigin(origin) != nil {
			http.Error(w, "invalid origin", 403)
			return
		}
		token := bearerOf(r.Header.Get("Authorization"))
		caller, err := s.options.Accounts.AuthenticateToken(r.Context(), token, s.options.Now())
		if err != nil && !errors.Is(err, access.ErrCredentials) && !errors.Is(err, access.ErrDisabled) {
			writeFailure(w, translateError(r.Context(), s.options.Log, "authenticate the MCP caller", err))
			return
		}
		if err != nil || caller.Kind != access.OfService {
			w.Header().Set("WWW-Authenticate", `Bearer realm="ordos-board"`)
			http.Error(w, "a valid service-account access token is required", 401)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	return nil
}

// toolHeaders are the request headers a tool call can set.
var toolHeaders = map[string]bool{"Idempotency-Key": true, "If-Match": true}

func mcpSchema(op *huma.Operation, definitions map[string]any) (map[string]any, error) {
	properties := map[string]any{}
	required := []string{}
	for _, location := range []string{"path", "query", "header"} {
		params := map[string]any{}
		mandatory := []string{}
		for _, p := range op.Parameters {
			if p.In != location || location == "header" && !toolHeaders[p.Name] {
				continue
			}
			params[p.Name] = p.Schema
			if p.Required {
				mandatory = append(mandatory, p.Name)
			}
		}
		if len(params) > 0 {
			properties[location] = map[string]any{"type": "object", "properties": params, "required": mandatory, "additionalProperties": false}
			if len(mandatory) > 0 {
				required = append(required, location)
			}
		}
	}
	if op.RequestBody != nil {
		if op.OperationID == "file-proof" {
			properties["body"] = map[string]any{"type": "object", "description": "Complete proof document in the published proof format."}
		} else {
			properties["body"] = op.RequestBody.Content["application/json"].Schema
		}
		if op.RequestBody.Required {
			required = append(required, "body")
		}
	}
	schema := map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
	encoded, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	encoded = bytes.ReplaceAll(encoded, []byte("#/components/schemas/"), []byte("#/$defs/"))
	var result map[string]any
	err = json.Unmarshal(encoded, &result)
	if err != nil {
		return nil, err
	}
	used := map[string]any{}
	var collect func(any)
	collect = func(node any) {
		switch value := node.(type) {
		case map[string]any:
			if ref, ok := value["$ref"].(string); ok && strings.HasPrefix(ref, "#/$defs/") {
				name := strings.TrimPrefix(ref, "#/$defs/")
				if _, found := used[name]; !found {
					used[name] = definitions[name]
					collect(definitions[name])
				}
			}
			for _, child := range value {
				collect(child)
			}
		case []any:
			for _, child := range value {
				collect(child)
			}
		}
	}
	collect(result["properties"])
	result["$defs"] = used
	return result, nil
}

type mcpArguments struct {
	Header map[string]string `json:"header"`
	Path   map[string]string `json:"path"`
	Query  map[string]any    `json:"query"`
	Body   json.RawMessage   `json:"body"`
}

func (s *Server) callMCP(ctx context.Context, request *mcp.CallToolRequest, method, path string, op *huma.Operation) (*mcp.CallToolResult, error) {
	fail := func(message string) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: message}}}, nil
	}
	var args mcpArguments
	decoder := json.NewDecoder(bytes.NewReader(request.Params.Arguments))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&args); err != nil {
		return fail("invalid tool arguments")
	}
	allowedPath, allowedQuery := map[string]bool{}, map[string]bool{}
	for _, p := range op.Parameters {
		if p.In == "path" {
			allowedPath[p.Name] = true
		}
		if p.In == "query" {
			allowedQuery[p.Name] = true
		}
	}
	for key, value := range args.Path {
		if !allowedPath[key] || value == "" || value == "." || value == ".." || strings.ContainsAny(value, "/\\") {
			return fail("invalid path parameter")
		}
		path = strings.ReplaceAll(path, "{"+key+"}", url.PathEscape(value))
	}
	if strings.Contains(path, "{") {
		return fail("missing path parameter")
	}
	query := url.Values{}
	for key, value := range args.Query {
		if !allowedQuery[key] {
			return fail("unknown query parameter")
		}
		values, ok := value.([]any)
		if !ok {
			values = []any{value}
		}
		for _, v := range values {
			switch v.(type) {
			case string, float64, bool:
				query.Add(key, fmt.Sprint(v))
			default:
				return fail("invalid query value")
			}
		}
	}
	if op.RequestBody == nil && len(args.Body) > 0 {
		return fail("this operation has no request body")
	}
	// The outer MCP request has already been routed. Start a fresh route context
	// so its POST method and parameters cannot select the inner HTTP operation.
	ctx = context.WithValue(ctx, chi.RouteCtxKey, chi.NewRouteContext())
	req, err := http.NewRequestWithContext(ctx, method, path+"?"+query.Encode(), bytes.NewReader(args.Body))
	if err != nil {
		return fail("invalid request")
	}
	if request.Extra == nil {
		return fail("missing authentication")
	}
	req.Header.Set("Authorization", request.Extra.Header.Get("Authorization"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	for key, value := range args.Header {
		allowed := false
		for _, parameter := range op.Parameters {
			if parameter.In == "header" && toolHeaders[key] && key == parameter.Name {
				allowed = true
			}
		}
		if !allowed {
			return fail("unknown header parameter")
		}
		req.Header.Set(key, value)
	}
	result := &mcpResponse{header: http.Header{}, status: 200}
	s.router.ServeHTTP(result, req)
	if result.overflow {
		return fail("response exceeded 2 MiB; the operation may have completed. Read a smaller page or download through the HTTP API")
	}
	text := result.body.String()
	if text == "" {
		text = fmt.Sprintf("HTTP %d", result.status)
	}
	return &mcp.CallToolResult{IsError: result.status >= 400, Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil
}

// Bound retained JSON responses; large document and file downloads use HTTP.
type mcpResponse struct {
	header   http.Header
	status   int
	body     bytes.Buffer
	overflow bool
}

func (w *mcpResponse) Header() http.Header    { return w.header }
func (w *mcpResponse) WriteHeader(status int) { w.status = status }
func (w *mcpResponse) Write(data []byte) (int, error) {
	if w.body.Len()+len(data) > 2<<20 {
		w.overflow = true
		return 0, errors.New("MCP response limit exceeded")
	}
	return w.body.Write(data)
}
