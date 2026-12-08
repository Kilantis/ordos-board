//go:build integration

package calls_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/calls"
)

// issuer is the board's own public origin: what a federation token names and
// what a receiver fetches this board's keys from.
const issuer = "https://ordos-board.example.net"

// endpoint answers like a server that issues tokens and accepts calls,
// recording what it received so the test can state what was sent.
type endpoint struct {
	server    *httptest.Server
	assertion string
	presented string
	body      string
	method    string
	refuse    bool
}

func serve(t *testing.T) *endpoint {
	t.Helper()
	e := &endpoint{}
	e.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/api/v1/auth/token":
			var asked struct {
				Assertion string `json:"assertion"`
			}
			_ = json.Unmarshal(body, &asked)
			e.assertion = asked.Assertion
			if e.refuse {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"accessToken": "issued-token", "tokenType": "Bearer"})
		default:
			e.presented, e.body, e.method = r.Header.Get("Authorization"), string(body), r.Method
			w.WriteHeader(http.StatusCreated)
		}
	}))
	t.Cleanup(e.server.Close)
	return e
}

func boardCredentials(t *testing.T) access.ServiceCredentials {
	t.Helper()
	credentials, _, err := access.GenerateServiceCredentials("ordos-board", "outgoing")
	if err != nil {
		t.Fatalf("generating the board's credentials: %v", err)
	}
	return credentials
}

func TestServiceCallPresentsATokenObtainedFromItsAudience(t *testing.T) {
	e := serve(t)
	sender := calls.NewSender(boardCredentials(t), issuer, nil)
	call := calls.Call{
		ID: "start", Name: "Ask ordos to code", Trigger: "coding", Method: "POST",
		Endpoint: e.server.URL + "/api/v1/runs", Authentication: calls.AsService,
		Audience: e.server.URL, Body: `{"element": "intent/{{intent.id}}"}`, Enabled: true,
	}
	delivery, err := sender.Send(t.Context(), call, map[string]string{calls.VariableIntent: "ORD-42"})
	if err != nil {
		t.Fatalf("sending the call: %v", err)
	}
	if !delivery.Delivered() || delivery.Status != http.StatusCreated {
		t.Fatalf("delivery reports %+v, want a created status", delivery)
	}
	if e.presented != "Bearer issued-token" {
		t.Errorf("the endpoint received %q, want the issued token", e.presented)
	}
	if e.body != `{"element": "intent/ORD-42"}` {
		t.Errorf("the endpoint received the body %s", e.body)
	}
	// The assertion the board signs must address the audience it was
	// configured with, so it cannot be replayed against another server.
	claims, _, err := access.ReadServiceAssertion(e.assertion)
	if err != nil {
		t.Fatalf("reading the assertion the board signed: %v", err)
	}
	if claims.Audience != e.server.URL || claims.Subject != "ordos-board" {
		t.Errorf("the board signed %+v, want an assertion from ordos-board for %s", claims, e.server.URL)
	}
}

// An endpoint that refuses to issue a token, or does not answer, is a failed
// delivery the board records; it is not a server fault.
func TestRefusedTokenIsAFailedDelivery(t *testing.T) {
	e := serve(t)
	e.refuse = true
	sender := calls.NewSender(boardCredentials(t), issuer, nil)
	call := calls.Call{
		ID: "start", Name: "Ask ordos to code", Trigger: "coding", Method: "POST",
		Endpoint: e.server.URL + "/api/v1/runs", Authentication: calls.AsService,
		Audience: e.server.URL, Enabled: true,
	}
	delivery, err := sender.Send(t.Context(), call, nil)
	if err != nil {
		t.Fatalf("sending the call: %v", err)
	}
	if delivery.Delivered() || !strings.Contains(delivery.Problem, e.server.URL+" refused the assertion with status") {
		t.Errorf("delivery reports %+v, want the audience's refusal", delivery)
	}
	if e.presented != "" {
		t.Error("the call was sent without a token")
	}
}

// A signing key the board cannot read is the board's own failure, reported as
// such rather than as a failed request.
func TestUnreadableSigningKeyIsReportedAsLocal(t *testing.T) {
	e := serve(t)
	sender := calls.NewStoredSender(func(context.Context) (access.ServiceCredentials, error) {
		return access.ServiceCredentials{}, errors.New("database is locked")
	}, issuer, nil)
	call := calls.Call{
		ID: "start", Name: "Ask ordos to code", Trigger: "coding", Method: "POST",
		Endpoint: e.server.URL + "/api/v1/runs", Authentication: calls.AsService,
		Audience: e.server.URL, Enabled: true,
	}
	delivery, err := sender.Send(t.Context(), call, nil)
	if err != nil {
		t.Fatalf("sending the call: %v", err)
	}
	if want := "could not obtain a credential: reading the outgoing signing key: database is locked"; delivery.Problem != want {
		t.Errorf("problem = %q, want %q", delivery.Problem, want)
	}
}

// A request that never reached the endpoint records the network cause, without
// the request URL and whatever its query carries.
func TestUnreachableEndpointRecordsTheCause(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	address := closed.URL
	closed.Close()
	const secret = "private-query-token"
	delivery, err := calls.NewSender(access.ServiceCredentials{}, "", nil).Send(t.Context(), calls.Call{
		ID: "ping", Name: "Ping", Trigger: "coding", Method: "POST",
		Endpoint: address + "/hook?token=" + secret, Authentication: calls.Unauthenticated, Enabled: true,
	}, nil)
	if err != nil {
		t.Fatalf("sending the call: %v", err)
	}
	if !strings.Contains(delivery.Problem, "connection refused") || strings.Contains(delivery.Problem, secret) {
		t.Errorf("problem = %q, want the connection failure without the URL", delivery.Problem)
	}
}

func TestFailedTransportRecordsTheCauseWithoutTheURL(t *testing.T) {
	untrusted := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(untrusted.Close)
	plain := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(plain.Close)
	closing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connection, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		connection.Close()
	}))
	t.Cleanup(closing.Close)
	const secret = "private-query-token"
	for _, tc := range []struct{ name, endpoint, cause string }{
		{"untrusted certificate", untrusted.URL, "certificate signed by unknown authority"},
		{"https endpoint answering http", strings.Replace(plain.URL, "http://", "https://", 1), "server gave HTTP response to HTTPS client"},
		{"connection closed", closing.URL, "EOF"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			delivery, err := calls.NewSender(access.ServiceCredentials{}, "", nil).Send(t.Context(), calls.Call{
				ID: "ping", Name: "Ping", Trigger: "coding", Method: "POST",
				Endpoint: tc.endpoint + "/hook?token=" + secret, Authentication: calls.Unauthenticated, Enabled: true,
			}, nil)
			if err != nil {
				t.Fatalf("sending the call: %v", err)
			}
			if !strings.Contains(delivery.Problem, tc.cause) || strings.Contains(delivery.Problem, secret) {
				t.Errorf("problem = %q, want %q without the URL", delivery.Problem, tc.cause)
			}
		})
	}
}

// A federation call carries a token the board signed itself: the endpoint is
// the only server that sees it, and nothing is exchanged anywhere first.
func TestFederationCallPresentsATokenTheBoardSignedItself(t *testing.T) {
	e := serve(t)
	credentials := boardCredentials(t)
	sender := calls.NewSender(credentials, issuer, nil)
	call := calls.Call{
		ID: "start", Name: "Ask ordos to code", Trigger: "coding", Method: "POST",
		Endpoint: e.server.URL + "/api/v1/runs", Authentication: calls.AsFederation,
		Audience: e.server.URL, Body: `{"element": "intent/{{intent.id}}"}`, Enabled: true,
	}
	delivery, err := sender.Send(t.Context(), call, map[string]string{calls.VariableIntent: "ORD-42"})
	if err != nil {
		t.Fatalf("sending the call: %v", err)
	}
	if !delivery.Delivered() || delivery.Status != http.StatusCreated {
		t.Fatalf("delivery reports %+v, want a created status", delivery)
	}
	if e.assertion != "" {
		t.Error("the board asked the audience for a token instead of signing one")
	}
	presented, found := strings.CutPrefix(e.presented, "Bearer ")
	if !found {
		t.Fatalf("the endpoint received %q, want a bearer token", e.presented)
	}
	claims := readClaims(t, presented)
	if claims["iss"] != issuer || claims["sub"] != credentials.Account ||
		claims["aud"] != e.server.URL || claims["call"] != "start" || claims["trigger"] != "coding" {
		t.Errorf("the endpoint received the claims %v", claims)
	}
}

// The public origin is what a receiver fetches the verifying keys from. Without
// an https one there is nothing it could check the token against, so the call
// is refused rather than sent with a token nobody can verify.
func TestFederationCallNeedsAnHTTPSIssuer(t *testing.T) {
	e := serve(t)
	sender := calls.NewSender(boardCredentials(t), "http://ordos-board.example.net", nil)
	call := calls.Call{
		ID: "start", Name: "Ask ordos to code", Trigger: "coding", Method: "POST",
		Endpoint: e.server.URL + "/api/v1/runs", Authentication: calls.AsFederation,
		Audience: e.server.URL, Enabled: true,
	}
	if _, err := sender.Send(t.Context(), call, nil); !errors.Is(err, calls.ErrIssuer) {
		t.Errorf("got %v, want a refusal naming the board's public origin", err)
	}
	if e.method != "" {
		t.Error("the endpoint was called with a token no receiver could verify")
	}
}

// readClaims decodes a presented token's claims without checking its signature;
// the signature is the token tests' subject, not this one's.
func readClaims(t *testing.T, token string) map[string]any {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("the token has %d parts, want three", len(parts))
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(parts[1])
	if err != nil {
		t.Fatalf("reading the claims: %v", err)
	}
	var claims map[string]any
	if err := json.Unmarshal(raw, &claims); err != nil {
		t.Fatalf("reading the claims: %v", err)
	}
	return claims
}

// Dropping the credential and sending anyway would change who the board is, so
// a service call without credentials is not sent at all.
func TestServiceCallNeedsTheBoardsCredentials(t *testing.T) {
	e := serve(t)
	sender := calls.NewSender(access.ServiceCredentials{}, "", nil)
	call := calls.Call{
		ID: "start", Name: "Ask ordos to code", Trigger: "coding", Method: "POST",
		Endpoint: e.server.URL + "/api/v1/runs", Authentication: calls.AsService,
		Audience: e.server.URL, Enabled: true,
	}
	if _, err := sender.Send(t.Context(), call, nil); !errors.Is(err, calls.ErrNoCredentials) {
		t.Errorf("got %v, want a refusal naming the missing credentials", err)
	}
	if e.presented != "" || e.method != "" {
		t.Error("the endpoint was called without the board's credentials")
	}
}

// The board resolves its outgoing key for every delivery. An installation whose
// key has not been initialized resolves nothing, and the delivery says the
// credentials are missing rather than failing on the way to reading them.
func TestStoredSenderWithoutAKeyReportsMissingCredentials(t *testing.T) {
	e := serve(t)
	sender := calls.NewStoredSender(func(context.Context) (access.ServiceCredentials, error) {
		return access.ServiceCredentials{}, nil
	}, issuer, nil)
	call := calls.Call{
		ID: "start", Name: "Ask ordos to code", Trigger: "coding", Method: "POST",
		Endpoint: e.server.URL + "/api/v1/runs", Authentication: calls.AsFederation,
		Audience: e.server.URL, Enabled: true,
	}
	if _, err := sender.Send(t.Context(), call, nil); !errors.Is(err, calls.ErrNoCredentials) {
		t.Errorf("got %v, want a refusal naming the missing credentials", err)
	}
	if e.method != "" {
		t.Error("the call was sent with no credential at all")
	}
}

// A redirect is another server asking for a request that carries a credential
// issued for the audience the configuration named.
func TestRedirectsAreNotFollowed(t *testing.T) {
	final := serve(t)
	redirecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, final.server.URL+"/api/v1/runs", http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirecting.Close)

	sender := calls.NewSender(boardCredentials(t), issuer, nil)
	call := calls.Call{
		ID: "start", Name: "Ask ordos to code", Trigger: "coding", Method: "POST",
		Endpoint: redirecting.URL + "/api/v1/runs", Authentication: calls.Unauthenticated, Enabled: true,
	}
	delivery, err := sender.Send(t.Context(), call, nil)
	if err != nil {
		t.Fatalf("sending the call: %v", err)
	}
	if delivery.Delivered() || delivery.Problem != "the endpoint redirected; redirects are not followed" {
		t.Errorf("delivery reports %+v, want a refused redirect", delivery)
	}
	if final.method != "" {
		t.Error("the request reached the server the redirect named")
	}
}

func TestUnansweredDeliveryIsRecordedWithoutFailing(t *testing.T) {
	silent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(silent.Close)
	sender := calls.NewSender(access.ServiceCredentials{}, "", nil)
	ctx, stop := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer stop()
	delivery, err := sender.Send(ctx, calls.Call{
		ID: "ping", Name: "Ping", Trigger: "coding", Method: "GET",
		Endpoint: silent.URL, Authentication: calls.Unauthenticated, Enabled: true,
	}, nil)
	if err != nil {
		t.Fatalf("sending the call: %v", err)
	}
	if delivery.Status != 0 || delivery.Problem == "" {
		t.Errorf("delivery reports %+v, want a recorded problem", delivery)
	}
}

func TestDeliveryHistoryDoesNotRecordCredentialsReflectedInRedirects(t *testing.T) {
	for _, authentication := range []calls.Authentication{calls.AsService, calls.Unauthenticated} {
		t.Run(string(authentication), func(t *testing.T) {
			const secret = "private-query-token"
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "/redirect?secret="+secret, http.StatusTemporaryRedirect)
			}))
			defer endpoint.Close()
			sender := calls.NewSender(boardCredentials(t), issuer, nil)
			delivery, err := sender.Send(t.Context(), calls.Call{
				ID: "redirect", Name: "Redirect", Method: "POST", Authentication: authentication,
				Endpoint: endpoint.URL + "/?token=" + secret, Audience: endpoint.URL,
			}, nil)
			if err != nil || delivery.Delivered() || delivery.Problem == "" {
				t.Fatalf("delivery=%+v error=%v", delivery, err)
			}
			if strings.Contains(delivery.Problem, secret) || strings.Contains(delivery.Problem, endpoint.URL) {
				t.Fatalf("delivery history exposed request or redirect: %s", delivery.Problem)
			}
		})
	}
}

func TestMalformedRedirectDoesNotExposeResponseSecrets(t *testing.T) {
	for _, authentication := range []calls.Authentication{calls.AsService, calls.Unauthenticated} {
		t.Run(string(authentication), func(t *testing.T) {
			const secret = "private-reflected-token"
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", "http://%invalid/"+secret)
				w.WriteHeader(http.StatusTemporaryRedirect)
			}))
			defer endpoint.Close()
			delivery, err := calls.NewSender(boardCredentials(t), issuer, nil).Send(t.Context(), calls.Call{
				ID: "redirect", Name: "Redirect", Method: "POST", Authentication: authentication,
				Endpoint: endpoint.URL, Audience: endpoint.URL,
			}, nil)
			if err != nil || delivery.Delivered() || delivery.Problem == "" {
				t.Fatalf("delivery=%+v error=%v", delivery, err)
			}
			if strings.Contains(delivery.Problem, secret) {
				t.Fatalf("response secret in history: %s", delivery.Problem)
			}
		})
	}
}
