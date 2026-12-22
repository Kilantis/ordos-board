package api

import (
	"encoding/json"

	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
)

// FrontendSchema returns the OpenAPI document of the routes the board serves,
// for the interface's generated operation list. It registers the routes
// without serving them, so no handler runs and no store is needed.
func FrontendSchema() ([]byte, error) {
	installFormat()
	router := chi.NewMux()
	server := &Server{router: router, api: humachi.New(router, apiConfig())}
	server.mount()
	return json.MarshalIndent(server.api.OpenAPI(), "", "  ")
}
