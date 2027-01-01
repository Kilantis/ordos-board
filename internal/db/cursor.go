package db

import (
	"encoding/json"
	"errors"
)

var ErrCursor = errors.New("invalid cursor position")

type Position struct {
	Value string `json:"value"`
	ID    string `json:"id"`
}

func EncodePosition(value, id string) string {
	data, _ := json.Marshal(Position{Value: value, ID: id})
	return string(data)
}

func DecodePosition(text string) (Position, error) {
	var position Position
	if err := json.Unmarshal([]byte(text), &position); err != nil || position.ID == "" {
		return Position{}, ErrCursor
	}
	return position, nil
}

// CursorSeparator separates an ordered value (timestamp or position) from an ID.
// Neither value may contain it. Query binding and encoding belong to the API.
const CursorSeparator = "|"
