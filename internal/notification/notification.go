// Package notification defines recorded events and their display summaries.
package notification

import "time"

// Notification records an event independently of webhook delivery.
type Notification struct {
	ID string `json:"id"`
	// Kind is one of the webhook event kinds, such as "intent.created" or
	// "proof.created".
	Kind string `json:"kind"`
	// Intent is empty for events outside an intent, such as brainstorm messages.
	Intent string `json:"intent,omitempty"`
	// Summary describes the event at the time it occurred.
	Summary string    `json:"summary"`
	At      time.Time `json:"at"`
}

// The limits below bound one notification.
const MaxSummaryBytes = 4000
