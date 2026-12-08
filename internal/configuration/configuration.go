// Package configuration defines runtime process states and outgoing webhooks.
// They are validated and saved together. Accounts use separate operations.
package configuration

import (
	"errors"
	"fmt"
	"net/url"
	"time"

	"code.kilantis.com/ordos-board/internal/calls"
	"code.kilantis.com/ordos-board/internal/process"
	"code.kilantis.com/ordos-board/internal/validate"
)

// Errors callers distinguish with errors.Is.
var (
	// ErrStale reports a save built on a version that is no longer current.
	// Somebody else saved in between, and overwriting their change silently is
	// not a thing a settings screen should do.
	ErrStale = errors.New("the configuration changed since it was read")

	// ErrStateInUse reports removing a process state that intents are in,
	// without a reassign entry covering it.
	ErrStateInUse = errors.New("a process state still in use cannot be removed")

	// ErrInvalidReassign reports a malformed reassign entry: an empty key, an
	// empty target, or a state reassigned to itself.
	ErrInvalidReassign = errors.New("invalid reassign entry")
)

// Connections is where the board reaches the products it works with.
type Connections struct {
	// OrdosAddress is where ordos is, used as the default when writing a call and
	// shown on the settings screen. A call still carries its own endpoint.
	OrdosAddress string `json:"ordosAddress"`
}

// Signing describes the board's own outgoing credentials. Only the public half
// is ever reported. Private keys are encrypted in SQLite with an installation
// key held outside the database; no API returns them.
type Signing struct {
	Account   string `json:"account"`
	KeyID     string `json:"keyId"`
	PublicKey string `json:"publicKey"`
}

// A Configuration is the whole saved document.
type Configuration struct {
	UploadLimit int64 `json:"uploadLimit"`
	// IDPrefix is combined with the counter to generate IDs such as ORD-42.
	// An empty prefix defaults to I.
	IDPrefix    string             `json:"idPrefix,omitempty"`
	Process     process.Definition `json:"process"`
	Calls       []calls.Call       `json:"calls"`
	Connections Connections        `json:"connections"`
	// Version increases with every save. A save carries the version it was
	// built on, which is what lets a stale edit be refused instead of applied.
	Version int64     `json:"version"`
	Updated time.Time `json:"updated"`
}

// MaxCalls bounds how many outgoing calls one installation configures. It keeps
// the settings screen, and the work a single trigger can start, bounded.
const MaxCalls = 200

// Check reports everything wrong with a configuration, including the parts that
// only make sense together: a call triggers on a state this process declares.
func (c Configuration) Check() error {
	if err := c.Process.Check(); err != nil {
		return err
	}
	var faults validate.Errors
	if c.UploadLimit < 1 {
		faults.Add("uploadLimit", "a positive byte limit", fmt.Sprint(c.UploadLimit))
	}
	if !validIDPrefix(c.IDPrefix) {
		faults.Add("idPrefix", "empty, or up to 20 letters, digits or dashes", validate.Quote(c.IDPrefix))
	}
	known := map[string]bool{}
	for _, state := range c.Process.States {
		known[state.Key] = true
	}
	if len(c.Calls) > MaxCalls {
		faults.Addf("calls", fmt.Sprintf("at most %d calls", MaxCalls), "%d", len(c.Calls))
	}
	seen := map[string]bool{}
	for at, call := range c.Calls {
		where := validate.Index("calls", at)
		if seen[call.ID] {
			faults.Add(validate.At(where, "id"), "an identifier used once", validate.Quote(call.ID))
		}
		seen[call.ID] = true
		var refusal *validate.Errors
		if err := call.Check(known); errors.As(err, &refusal) {
			for _, fault := range refusal.Fields {
				faults.Add(validate.At(where, fault.Field), fault.Want, fault.Got)
			}
		}
	}
	if address := c.Connections.OrdosAddress; address != "" {
		parsed, err := url.Parse(address)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
			faults.Add("connections.ordosAddress", "an http or https address without credentials", validate.Quote(address))
		}
	}
	return faults.Err()
}

// validIDPrefix accepts the empty string or up to 20 letters, digits or
// dashes: what an intent identifier can start with.
func validIDPrefix(prefix string) bool {
	if len(prefix) > 20 {
		return false
	}
	for i := range len(prefix) {
		letter := prefix[i]
		switch {
		case letter >= 'a' && letter <= 'z', letter >= 'A' && letter <= 'Z',
			letter >= '0' && letter <= '9', letter == '-':
		default:
			return false
		}
	}
	return true
}
