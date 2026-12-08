package db

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var ErrCursor = errors.New("invalid cursor position")

type Position struct {
	Value any    `json:"value"`
	ID    string `json:"id"`
}

func EncodePosition(value any, id string) string {
	data, _ := json.Marshal(Position{Value: value, ID: id})
	return string(data)
}

func DecodePosition(text string) (Position, error) {
	var position Position
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	if err := decoder.Decode(&position); err != nil || position.ID == "" {
		return position, ErrCursor
	}
	switch value := position.Value.(type) {
	case string:
	case json.Number:
		number, err := value.Int64()
		if err != nil {
			return position, ErrCursor
		}
		position.Value = number
	default:
		return position, fmt.Errorf("%w: unsupported value", ErrCursor)
	}
	return position, nil
}

// CursorSeparator separates an ordered value (timestamp or position) from an ID.
// Neither value may contain it. Query binding and encoding belong to the API.
const CursorSeparator = "|"
