// Package calls configures and sends outgoing webhooks. Callers decide when
// to trigger them; saving a configuration never sends a request.
package calls

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"code.kilantis.com/ordos-board/internal/validate"
)

// Authentication is how a call proves who it is to the server it addresses.
type Authentication string

const (
	// Unauthenticated sends the request as it is. The endpoint decides whether
	// it wants it.
	Unauthenticated Authentication = "none"

	// AsService exchanges the board's own signed assertion for a short access
	// token at the audience, and sends that token as a bearer credential. The
	// board's signing key never leaves the server.
	AsService Authentication = "service"

	// AsFederation sends a short-lived token signed by this board.
	AsFederation Authentication = "federation"
)

// Valid reports whether the authentication method is supported.
func (a Authentication) Valid() bool {
	return a == Unauthenticated || a == AsService || a == AsFederation
}

// UsesCredentials reports whether the call requires an audience.
func (a Authentication) UsesCredentials() bool { return a == AsService || a == AsFederation }

// Events that can trigger a call besides an intent reaching a process state.
// A trigger is either one of these or the key of a configured state.
const (
	OnIntentComment             = "intent.comment"
	OnTopicMessage              = "topic.message"
	OnRoadmapMessage            = "roadmap.message"
	OnIntentCreated             = "intent.created"
	OnIntentUpdated             = "intent.updated"
	OnIntentDependenciesChanged = "intent.dependencies.changed"
	OnIntentStateChanged        = "intent.state.changed"
	OnIntentClosed              = "intent.closed"
	OnIntentOpened              = "intent.opened"
	OnTopicCreated              = "topic.created"
	OnTopicUpdated              = "topic.updated"
	OnTopicArchived             = "topic.archived"
	OnTopicUnarchived           = "topic.unarchived"
	OnTopicDeleted              = "topic.deleted"
	OnProofCreated              = "proof.created"
	OnIntentCommentUpdated      = "intent.comment.updated"
	OnIntentCommentDeleted      = "intent.comment.deleted"
	OnTopicMessageUpdated       = "topic.message.updated"
	OnTopicMessageDeleted       = "topic.message.deleted"
	OnRoadmapMessageUpdated     = "roadmap.message.updated"
	OnRoadmapMessageDeleted     = "roadmap.message.deleted"

	// OnRunMergeRequestReady fires when a merge request is first reported ready
	// or changes from draft to ready.
	OnRunMergeRequestReady = "run.mergeRequest.ready"
)

var events = []string{
	OnIntentComment,
	OnTopicMessage,
	OnRoadmapMessage,
	OnIntentCreated,
	OnIntentUpdated,
	OnIntentDependenciesChanged,
	OnIntentStateChanged, OnIntentClosed, OnIntentOpened,
	OnTopicCreated,
	OnTopicUpdated,
	OnTopicArchived,
	OnTopicUnarchived,
	OnTopicDeleted,
	OnProofCreated,
	OnIntentCommentUpdated,
	OnIntentCommentDeleted,
	OnTopicMessageUpdated,
	OnTopicMessageDeleted,
	OnRoadmapMessageUpdated,
	OnRoadmapMessageDeleted,
	OnRunMergeRequestReady,
}

// Events returns a copy of the triggers that are not process states.
func Events() []string {
	return slices.Clone(events)
}

// IsEvent reports whether a trigger names one of the events above.
func IsEvent(trigger string) bool {
	return slices.Contains(events, trigger)
}

// methods are the HTTP methods a configured call may use. A test can send a
// mutating one, deliberately: that is what a person is testing.
var methods = []string{"GET", "POST", "PUT", "PATCH", "DELETE"}

// Methods returns a copy of the methods a call may use.
func Methods() []string {
	return slices.Clone(methods)
}

// A Call is one configured outgoing request.
type Call struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Trigger is a process state key or one of the events above.
	Trigger string `json:"trigger"`
	Method  string `json:"method"`
	// Endpoint is the full address, including its scheme and path. A call
	// carries its own endpoint rather than a path joined to a shared address,
	// so reading the configuration says exactly where each request goes.
	Endpoint string `json:"endpoint"`
	// Authentication and Audience say how the request identifies itself. The
	// audience is the server the token is addressed to, and for a service call
	// also the one it is obtained from; keeping it explicit is what lets the
	// board refuse to send a credential somewhere the configuration did not
	// name.
	Authentication Authentication `json:"authentication"`
	Audience       string         `json:"audience,omitempty"`
	// Body is a JSON template. It may use the variables the triggering event
	// declares, such as {{intent.id}}.
	Body string `json:"body,omitempty"`
	// Enabled says whether the trigger delivers it. A disabled call can still
	// be tested explicitly, which is how somebody prepares one.
	Enabled bool `json:"enabled"`
}

// The limits below bound one configured call.
const (
	MaxIDBytes       = 64
	MaxNameBytes     = 200
	MaxEndpointBytes = 2000
	MaxBodyBytes     = 64 * 1024
)

// Check reports everything wrong with a call. Known is the set of process state
// keys the installation configures, because a trigger is either one of those or
// a declared event.
func (c Call) Check(known map[string]bool) error {
	var faults validate.Errors
	if !isIdentifier(c.ID) {
		faults.Add("id", fmt.Sprintf("1 to %d letters, digits, dashes or dots", MaxIDBytes), validate.Quote(c.ID))
	}
	if c.Name == "" || len(c.Name) > MaxNameBytes {
		faults.Add("name", fmt.Sprintf("a name of 1 to %d bytes", MaxNameBytes), validate.Quote(c.Name))
	}
	if !IsEvent(c.Trigger) && !known[c.Trigger] {
		faults.Add("trigger", "a configured process state or a declared event", validate.Quote(c.Trigger))
	}
	if !isMethod(c.Method) {
		faults.Add("method", strings.Join(methods, ", "), validate.Quote(c.Method))
	}
	if err := checkEndpoint(c.Endpoint); err != nil {
		faults.Add("endpoint", err.Error(), validate.Quote(c.Endpoint))
	}
	if !c.Authentication.Valid() {
		faults.Add("authentication", "none, service or federation", validate.Quote(string(c.Authentication)))
	}
	if c.Authentication.UsesCredentials() {
		if err := checkEndpoint(c.Audience); err != nil {
			faults.Add("audience", "the address of the server the token addresses: "+err.Error(), validate.Quote(c.Audience))
		} else {
			if c.Authentication == AsFederation && !httpsOrigin(c.Audience) {
				faults.Add("audience", "an https origin, such as https://ordos.example.net", validate.Quote(c.Audience))
			}
			// A credential is issued for one audience. Sending it to a host
			// that audience does not cover would hand the board's token to
			// somebody else.
			if !sameOrigin(c.Audience, c.Endpoint) {
				faults.Add("endpoint", "an address at the audience "+c.Audience, validate.Quote(c.Endpoint))
			}
		}
	} else if c.Audience != "" {
		faults.Add("audience", "nothing, because the call is unauthenticated", validate.Quote(c.Audience))
	}
	if len(c.Body) > MaxBodyBytes {
		faults.Addf("body", fmt.Sprintf("at most %d bytes", MaxBodyBytes), "%d bytes", len(c.Body))
	} else if body := strings.TrimSpace(c.Body); body != "" {
		values := make(map[string]string, len(variables))
		for _, name := range variables {
			values[name] = "value"
		}
		if _, err := Render(body, values); err != nil {
			faults.Add("body", "valid JSON, with or without variables", "text that is not JSON")
		}
	}
	return faults.Err()
}

// checkEndpoint requires an HTTP(S) URL without embedded credentials.
func checkEndpoint(address string) error {
	if address == "" {
		return fmt.Errorf("a full http or https address")
	}
	if len(address) > MaxEndpointBytes {
		return fmt.Errorf("an address of at most %d bytes", MaxEndpointBytes)
	}
	parsed, err := url.Parse(address)
	if err != nil {
		return fmt.Errorf("a valid address")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("an http or https address")
	}
	if parsed.Host == "" {
		return fmt.Errorf("an address naming a host")
	}
	if parsed.User != nil {
		return fmt.Errorf("an address without embedded credentials")
	}
	return nil
}

// sameOrigin reports whether the endpoint belongs to the audience: same scheme
// and same host, so a token issued for the audience is only ever sent there.
func sameOrigin(audience, endpoint string) bool {
	issuer, err := url.Parse(audience)
	if err != nil {
		return false
	}
	target, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	return strings.EqualFold(issuer.Scheme, target.Scheme) && strings.EqualFold(issuer.Host, target.Host)
}

// isMethod reports whether the method is one a call may use.
func isMethod(method string) bool {
	return slices.Contains(methods, method)
}

// isIdentifier accepts a call identifier.
func isIdentifier(id string) bool {
	if id == "" || len(id) > MaxIDBytes {
		return false
	}
	for i := range len(id) {
		letter := id[i]
		switch {
		case letter >= 'a' && letter <= 'z', letter >= 'A' && letter <= 'Z',
			letter >= '0' && letter <= '9', letter == '-', letter == '_', letter == '.':
		default:
			return false
		}
	}
	return true
}
