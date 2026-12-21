package api

import (
	"encoding/json"
	"testing"
)

// The interface decides what it shows from the permission the contract gives
// each operation, including routes that check their permission themselves.
func TestFrontendSchemaNamesEachOperationPermission(t *testing.T) {
	document, err := FrontendSchema()
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
			Permission  string `json:"x-ordos-board-permission"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(document, &schema); err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	for path, methods := range schema.Paths {
		for method, operation := range methods {
			if operation.OperationID == "" {
				t.Errorf("%s %s has no operation ID", method, path)
			}
			if _, twice := found[operation.OperationID]; twice {
				t.Errorf("operation ID %s is used twice", operation.OperationID)
			}
			found[operation.OperationID] = operation.Permission
		}
	}
	for operation, want := range map[string]string{
		"list-intents":                   "intents.list",
		"mark-notification-read":         "notifications.list",
		"mark-all-notifications-read":    "notifications.list",
		"mark-intent-notifications-read": "intents.notifications.list",
		"mark-topic-comments-read":       "topics.comments.list",
		"me":                             "",
	} {
		if got, listed := found[operation]; !listed || got != want {
			t.Errorf("%s: permission %q (listed %t), want %q", operation, got, listed, want)
		}
	}
}
