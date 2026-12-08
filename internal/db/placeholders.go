package db

import "strings"

// Placeholders builds a SQL parameter list for a nonempty IN clause.
func Placeholders(count int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", count), ", ")
}
