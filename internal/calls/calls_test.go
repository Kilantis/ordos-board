package calls_test

import (
	"errors"
	"testing"

	"code.kilantis.com/ordos-board/internal/calls"
	"code.kilantis.com/ordos-board/internal/validate"
)

// states is what the installation configures; a trigger is one of these or a
// declared event.
var states = map[string]bool{"coding": true, "released": true}

func call() calls.Call {
	return calls.Call{
		ID: "start-coding", Name: "Ask ordos to code", Trigger: "coding",
		Method: "POST", Endpoint: "https://ordos.example.net/api/v1/runs",
		Authentication: calls.AsService, Audience: "https://ordos.example.net",
		Body: `{"element": "intent/{{intent.id}}"}`, Enabled: true,
	}
}

func TestConfiguredCallIsAccepted(t *testing.T) {
	if err := call().Check(states); err != nil {
		t.Fatalf("a valid call was refused: %v", err)
	}
	unauthenticated := call()
	unauthenticated.Authentication, unauthenticated.Audience = calls.Unauthenticated, ""
	if err := unauthenticated.Check(states); err != nil {
		t.Errorf("an unauthenticated call was refused: %v", err)
	}
}

func TestTriggerIsAStateOrADeclaredEvent(t *testing.T) {
	for _, trigger := range append(calls.Events(), "coding", "released") {
		one := call()
		one.Trigger = trigger
		if err := one.Check(states); err != nil {
			t.Errorf("trigger %s was refused: %v", trigger, err)
		}
	}
	for _, trigger := range []string{"", "reviewing", "intent.deleted"} {
		one := call()
		one.Trigger = trigger
		if err := one.Check(states); err == nil {
			t.Errorf("trigger %q was accepted", trigger)
		}
	}
}

// A credential is issued for one audience. Sending it anywhere else would hand
// the board's identity to a server the configuration never named.
func TestServiceCallOnlySendsItsTokenToItsAudience(t *testing.T) {
	elsewhere := call()
	elsewhere.Endpoint = "https://somewhere-else.example.net/api/v1/runs"
	err := elsewhere.Check(states)
	var refusal *validate.Errors
	if !errors.As(err, &refusal) {
		t.Fatalf("got %v, want a refusal", err)
	}
	if refusal.Fields[0].Field != "endpoint" {
		t.Errorf("refusal names %s, want the endpoint", refusal.Fields[0].Field)
	}
	missing := call()
	missing.Audience = ""
	if err := missing.Check(states); err == nil {
		t.Error("a service call without an audience was accepted")
	}
	unauthenticated := call()
	unauthenticated.Authentication = calls.Unauthenticated
	if err := unauthenticated.Check(states); err == nil {
		t.Error("an unauthenticated call kept an audience nothing uses")
	}
}

// A federation call signs its own token for the audience, so the audience is
// required and the endpoint is bound to it exactly as a service call's is.
func TestFederationCallIsBoundToItsAudience(t *testing.T) {
	federated := call()
	federated.Authentication = calls.AsFederation
	if err := federated.Check(states); err != nil {
		t.Fatalf("a federation call was refused: %v", err)
	}
	elsewhere := federated
	elsewhere.Endpoint = "https://somewhere-else.example.net/api/v1/runs"
	if err := elsewhere.Check(states); err == nil {
		t.Error("a federation call sending its token off its audience was accepted")
	}
	missing := federated
	missing.Audience = ""
	if err := missing.Check(states); err == nil {
		t.Error("a federation call without an audience was accepted")
	}
	unknown := federated
	unknown.Authentication = "bearer"
	if err := unknown.Check(states); err == nil {
		t.Error("an unknown authentication method was accepted")
	}
}

// A federation token is verified at its audience against the keys this board
// publishes, so the audience names that receiver's origin: https, and nothing
// beyond the origin. A service call, which exchanges its assertion at the
// audience rather than being verified there, keeps accepting a plain address.
func TestFederationCallAddressesAnHTTPSOrigin(t *testing.T) {
	for _, audience := range []string{
		"http://ordos.example.net", "https://ordos.example.net/api", "https://ordos.example.net?tenant=1",
	} {
		one := call()
		one.Authentication, one.Audience = calls.AsFederation, audience
		one.Endpoint = audience + "/api/v1/runs"
		err := one.Check(states)
		var refusal *validate.Errors
		if !errors.As(err, &refusal) {
			t.Fatalf("the audience %q was accepted: %v", audience, err)
		}
		if refusal.Fields[0].Field != "audience" {
			t.Errorf("the audience %q was refused as %s", audience, refusal.Fields[0].Field)
		}
	}
	// An origin written with its trailing slash is the same origin.
	slashed := call()
	slashed.Authentication, slashed.Audience = calls.AsFederation, "https://ordos.example.net/"
	if err := slashed.Check(states); err != nil {
		t.Errorf("an audience written with a trailing slash was refused: %v", err)
	}
	service := call()
	service.Audience, service.Endpoint = "http://ordos.example.net", "http://ordos.example.net/api/v1/runs"
	if err := service.Check(states); err != nil {
		t.Errorf("a service call to a plain address was refused: %v", err)
	}
}

func TestEndpointsAreHTTPAddressesWithoutCredentials(t *testing.T) {
	for _, endpoint := range []string{
		"", "ordos.example.net/runs", "file:///etc/passwd",
		"https://user:secret@ordos.example.net/runs", "https:///runs",
	} {
		one := call()
		one.Endpoint, one.Audience, one.Authentication = endpoint, "", calls.Unauthenticated
		if err := one.Check(states); err == nil {
			t.Errorf("endpoint %q was accepted", endpoint)
		}
	}
}

func TestMethodAndBodyAreChecked(t *testing.T) {
	wrongMethod := call()
	wrongMethod.Method = "FETCH"
	if err := wrongMethod.Check(states); err == nil {
		t.Error("an unknown method was accepted")
	}
	wrongBody := call()
	wrongBody.Body = `{"element": }`
	if err := wrongBody.Check(states); err == nil {
		t.Error("a body that is not JSON was accepted")
	}
	empty := call()
	empty.Body = "  "
	if err := empty.Check(states); err != nil {
		t.Errorf("a call with no body was refused: %v", err)
	}
}

func TestRenderFillsDeclaredVariablesOnly(t *testing.T) {
	body, err := calls.Render(`{"element": "intent/{{intent.id}}", "note": "{{message}}", "kept": "{{intent.title}}"}`,
		map[string]string{calls.VariableIntent: "ORD-42", calls.VariableMessage: `he said "now"`})
	if err != nil {
		t.Fatalf("rendering the body: %v", err)
	}
	want := `{"element": "intent/ORD-42", "note": "he said \"now\"", "kept": "{{intent.title}}"}`
	if body != want {
		t.Errorf("got %s, want %s", body, want)
	}
}

// A quotation mark in a comment must not be able to close the string it sits in
// and add fields to the request the board sends.
func TestRenderedBodyStaysOneJSONDocument(t *testing.T) {
	body, err := calls.Render(`{"note": "{{message}}"}`,
		map[string]string{calls.VariableMessage: `", "role": "admin`})
	if err != nil {
		t.Fatalf("rendering the body: %v", err)
	}
	if body != `{"note": "\", \"role\": \"admin"}` {
		t.Errorf("got %s, want the value kept inside its string", body)
	}
}

func TestRenderRefusesABodyThatStopsBeingJSON(t *testing.T) {
	if _, err := calls.Render(`{"element": {{intent.id}}`, map[string]string{calls.VariableIntent: "ORD-42"}); err == nil {
		t.Error("a rendered body that is not JSON was accepted")
	}
	if body, err := calls.Render("   ", nil); err != nil || body != "" {
		t.Errorf("an empty template rendered %q with %v", body, err)
	}
}

func TestRenderPreservesPlaceholdersInValues(t *testing.T) {
	body, err := calls.Render(`{"intent":"{{intent.id}}","message":"{{message}}"}`,
		map[string]string{calls.VariableIntent: "{{message}}", calls.VariableMessage: "hello"})
	if err != nil || body != `{"intent":"{{message}}","message":"hello"}` {
		t.Fatalf("rendered %q: %v", body, err)
	}
	if _, err := calls.Render(`{"value": {{unknown}}}`, nil); err == nil {
		t.Fatal("accepted a rendered body that is not JSON")
	}
}

func TestBodyVariablesMustBeInsideJSONStrings(t *testing.T) {
	for _, body := range []string{`{"id":{{intent.id}}}`, `{"text":{{message}}}`, `{"value":{{unknown}}}`} {
		configured := call()
		configured.Body = body
		if err := configured.Check(states); err == nil {
			t.Fatalf("accepted unusable template %s", body)
		}
	}
}
