package api

import (
	"encoding/base64"
	"encoding/json"
)

// cursor binds a continuation position to its query filters and order.
type cursor struct {
	// Query describes the filters and order the cursor was made under.
	Query string `json:"query"`
	// Position is what the store hands back to continue from.
	Position string `json:"position"`
}

// cursorEncoding avoids padding and characters that would need escaping in a
// query string.
var cursorEncoding = base64.RawURLEncoding

// encodeCursor prepares a continuation for the caller to send back unchanged.
// An empty position means the page was the last one.
func encodeCursor(query, position string) string {
	if position == "" {
		return ""
	}
	encoded, _ := json.Marshal(cursor{Query: query, Position: position})
	return cursorEncoding.EncodeToString(encoded)
}

// decodeCursor checks the cursor’s query and returns its continuation position.
func decodeCursor(encoded, query string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	raw, err := cursorEncoding.DecodeString(encoded)
	if err != nil {
		return "", NewErrorf(InvalidArgument, "field cursor: %s cannot be read", truncateDiagnostic(encoded))
	}
	var decoded cursor
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return "", NewErrorf(InvalidArgument, "field cursor: %s cannot be read", truncateDiagnostic(encoded))
	}
	if decoded.Query != query {
		return "", NewError(InvalidArgument,
			"field cursor: this cursor belongs to another query; start again from the first page")
	}
	return decoded.Position, nil
}

// viewQuery binds a continuation to the complete filtered and ordered request.
func viewQuery(name string, values ...any) string {
	encoded, _ := json.Marshal(values)
	return name + ":" + string(encoded)
}
