package api

import (
	"encoding/json"
	"testing"

	"code.kilantis.com/ordos-board/internal/access"
)

// Each route permission is in the catalog, and each catalog permission
// authorizes at least one route.
func TestPermissionCatalogMatchesRoutes(t *testing.T) {
	document, err := FrontendSchema()
	if err != nil {
		t.Fatal(err)
	}
	var contract struct {
		Paths map[string]map[string]struct {
			Permission access.Permission `json:"x-ordos-board-permission"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(document, &contract); err != nil {
		t.Fatal(err)
	}
	used := map[access.Permission]bool{}
	for path, methods := range contract.Paths {
		for method, operation := range methods {
			if operation.Permission == "" {
				continue
			}
			if !operation.Permission.Valid() {
				t.Errorf("%s %s requires %q, absent from the catalog", method, path, operation.Permission)
			}
			used[operation.Permission] = true
		}
	}
	for _, permission := range access.Permissions() {
		if !used[permission] {
			t.Errorf("%s authorizes no route", permission)
		}
	}
}
