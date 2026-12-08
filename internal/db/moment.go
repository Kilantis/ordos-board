package db

import (
	"fmt"
	"time"
)

// TimeLayout uses fixed-width fractional seconds so UTC timestamps sort
// chronologically when compared as text.
const TimeLayout = "2006-01-02T15:04:05.000000000Z07:00"

// Moment formats a timestamp for storage. It converts to UTC so two rows
// written in different zones remain comparable.
func Moment(at time.Time) string { return at.UTC().Format(TimeLayout) }

// ReadMoment parses a stored timestamp, returning it in UTC. The error names
// the value so a corrupted row can be found.
func ReadMoment(stored string) (time.Time, error) {
	at, err := time.Parse(TimeLayout, stored)
	if err != nil {
		return time.Time{}, fmt.Errorf("parsing the timestamp %q: %w", stored, err)
	}
	return at.UTC(), nil
}
