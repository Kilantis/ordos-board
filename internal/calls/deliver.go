package calls

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"code.kilantis.com/ordos-board/internal/access"
)

// Variables a body template may use. A template is limited to these keys, so a
// call cannot be written to interpolate something the triggering event never
// declared.
const (
	VariableIntent  = "intent.id"
	VariableTopic   = "topic.id"
	VariableMessage = "message"
	VariableComment = "comment.id"
	VariableProof   = "proof.id"
	VariableRun     = "run.id"
)

// variables lists the keys a body template may use.
var variables = []string{VariableIntent, VariableTopic, VariableMessage, VariableComment, VariableProof, VariableRun}

// Variables returns a copy of the keys a body template may use.
func Variables() []string {
	return slices.Clone(variables)
}

// Timeout bounds one delivery, including obtaining a token. An endpoint that
// has not answered by then is not going to make the interface wait longer.
const Timeout = 10 * time.Second

// maxReadBytes bounds what the board reads back. A delivery's answer is
// recorded as a status and a short diagnostic; the body is not rendered
// anywhere, so there is no reason to hold a large one in memory.
const maxReadBytes = 8 * 1024

// A Delivery is what happened when a call was sent.
type Delivery struct {
	// Status is the HTTP status the endpoint answered with, or zero when the
	// request never got an answer.
	Status int `json:"status"`
	// Elapsed is how long the delivery took.
	Elapsed time.Duration `json:"-"`
	// Problem explains a delivery that did not reach an answer, bounded and
	// free of anything the board sent.
	Problem string `json:"problem,omitempty"`
}

// Delivered reports whether the endpoint answered with a success status.
func (d Delivery) Delivered() bool { return d.Status >= 200 && d.Status < 300 }

// A Sender delivers configured calls. It holds the board's own signing
// credentials, which never leave the server: the interface asks the board to
// send, and the board is what signs.
type Sender struct {
	client      *http.Client
	credentials access.ServiceCredentials
	// issuer is the board's public origin, which a federation token names and
	// a receiver fetches this board's keys from.
	issuer  string
	now     func() time.Time
	resolve func(context.Context) (access.ServiceCredentials, error)
}

// NewSender creates a webhook sender. Authenticated calls require signing credentials,
// and federation calls also require the board's public origin as their issuer.
// Redirects are rejected to avoid forwarding credentials to another endpoint.
func NewSender(credentials access.ServiceCredentials, issuer string, now func() time.Time) *Sender {
	if now == nil {
		now = time.Now
	}
	return &Sender{
		client: &http.Client{
			Timeout: Timeout,
			CheckRedirect: func(request *http.Request, via []*http.Request) error {
				return errRedirect
			},
		},
		credentials: credentials,
		issuer:      issuer,
		now:         now,
	}
}

// ErrInvalidTemplate is a permanent preparation failure.
var ErrInvalidTemplate = errors.New("invalid webhook body template")

// ErrNoCredentials reports missing outgoing signing credentials.
var ErrNoCredentials = errors.New("the board has no outgoing signing credentials; initialize the outgoing signing key")

var errRedirect = errors.New("the endpoint redirected; redirects are not followed")

// PreparationProblem describes an error returned by SendDelivery for the
// delivery history. Known causes are fixed texts; other errors can quote the
// endpoint, so they are summarized.
func PreparationProblem(err error) string {
	for _, known := range []error{ErrNoCredentials, ErrIssuer, ErrInvalidTemplate} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return "could not build the webhook request"
}

// deliveryProblem records why a delivery got no answer, bounded so an
// endpoint cannot fill the board's records with its own text.
func deliveryProblem(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "the request timed out"
	case errors.Is(err, context.Canceled):
		return "the request was cancelled"
	}
	message := strings.ReplaceAll(err.Error(), "\n", " ")
	const most = 300
	if len(message) <= most {
		return message
	}
	end := most
	for end > 0 && !utf8.RuneStart(message[end]) {
		end--
	}
	return message[:end] + "…"
}

// TransportProblem describes a failed HTTP exchange in the same bounded words
// a delivery records, without quoting anything the server sent.
func TransportProblem(err error) string {
	return deliveryProblem(transportCause(err))
}

// transportCause keeps known connection failures. Other HTTP errors can quote
// response headers, including a malformed redirect containing credentials.
func transportCause(err error) error {
	for _, known := range []error{errRedirect, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, known) {
			return known
		}
	}
	if cause, ok := networkCause(err); ok {
		return cause
	}
	return errors.New("the HTTP request failed")
}

// networkCause returns the failure of an HTTP exchange when it carries no
// response text: certificate, connection and transport errors. HTTP parsing
// errors are excluded because they can quote the bytes the server sent.
func networkCause(err error) (error, bool) {
	var certificate *tls.CertificateVerificationError
	if errors.As(err, &certificate) {
		return certificate, true
	}
	for _, known := range []error{http.ErrSchemeMismatch, io.ErrUnexpectedEOF, io.EOF} {
		if errors.Is(err, known) {
			return known, true
		}
	}
	var connection *net.OpError
	if errors.As(err, &connection) {
		switch connection.Op {
		case "dial", "read", "write":
			return connection, true
		case "proxyconnect":
			// The proxy's own answer can be quoted inside; keep only safe causes.
			if inner, ok := networkCause(connection.Err); ok {
				return &net.OpError{Op: connection.Op, Net: connection.Net, Err: inner}, true
			}
		}
	}
	return nil, false
}

// Send renders and delivers a configured webhook. Network and HTTP failures
// are reported in Delivery; errors indicate that the request could not be built.
func (s *Sender) Send(ctx context.Context, call Call, values map[string]string) (Delivery, error) {
	return s.SendDelivery(ctx, call, values, "")
}

// SendDelivery keeps the same idempotency key across retries of one event.
func (s *Sender) SendDelivery(ctx context.Context, call Call, values map[string]string, id string) (Delivery, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	body, err := Render(call.Body, values)
	if err != nil {
		return Delivery{}, fmt.Errorf("%w: %v", ErrInvalidTemplate, err)
	}
	started := s.now()
	request, err := http.NewRequestWithContext(ctx, call.Method, call.Endpoint, strings.NewReader(body))
	if err != nil {
		return Delivery{}, fmt.Errorf("building the request for the call %s: %w", call.Name, err)
	}
	if id != "" {
		request.Header.Set("Idempotency-Key", id)
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if call.Authentication.UsesCredentials() {
		token, err := s.credential(ctx, call)
		if err != nil {
			// A missing key or an origin no verifier could use is the
			// installation's, not the endpoint's: retrying would repeat it.
			if errors.Is(err, ErrNoCredentials) || errors.Is(err, ErrIssuer) {
				return Delivery{}, err
			}
			return Delivery{Elapsed: s.now().Sub(started), Problem: "could not obtain a credential: " + deliveryProblem(err)}, nil
		}
		request.Header.Set("Authorization", "Bearer "+token)
	}
	answer, err := s.client.Do(request)
	if err != nil {
		return Delivery{Elapsed: s.now().Sub(started), Problem: deliveryProblem(transportCause(err))}, nil
	}
	defer answer.Body.Close()
	// The answer is read and discarded so the connection can be reused; nothing
	// the endpoint returns is rendered anywhere.
	_, _ = io.Copy(io.Discard, io.LimitReader(answer.Body, maxReadBytes))
	return Delivery{Status: answer.StatusCode, Elapsed: s.now().Sub(started)}, nil
}

// credential produces what the call presents: a token obtained at the audience,
// or, for a federation call, one the board signs itself.
func (s *Sender) credential(ctx context.Context, call Call) (string, error) {
	if call.Authentication == AsFederation {
		credentials, err := s.signing(ctx)
		if err != nil {
			return "", err
		}
		return federationToken(credentials, s.issuer, call, s.now())
	}
	return s.token(ctx, call.Audience)
}

// signing resolves the outgoing credentials one delivery signs with.
func (s *Sender) signing(ctx context.Context) (access.ServiceCredentials, error) {
	credentials := s.credentials
	if s.resolve != nil {
		var err error
		credentials, err = s.resolve(ctx)
		if err != nil {
			return access.ServiceCredentials{}, fmt.Errorf("reading the outgoing signing key: %w", err)
		}
	}
	if credentials.PrivateKey == "" {
		return access.ServiceCredentials{}, ErrNoCredentials
	}
	return credentials, nil
}

// Credential produces the bearer credential the board presents to audience
// as another client of the same server, such as the ordos reader: a token
// exchanged at the audience, or one the board signs itself for a federation.
func (s *Sender) Credential(ctx context.Context, mode Authentication, audience string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	switch mode {
	case AsService, AsFederation:
		return s.credential(ctx, Call{Name: "ordos runs", Authentication: mode, Audience: audience})
	}
	return "", fmt.Errorf("the %q authentication presents no credential", mode)
}

// token exchanges the server’s signed assertion for an access token at the configured audience.
func (s *Sender) token(ctx context.Context, audience string) (string, error) {
	credentials, err := s.signing(ctx)
	if err != nil {
		return "", err
	}
	assertion, err := credentials.Assertion(audience, s.now())
	if err != nil {
		return "", fmt.Errorf("signing the assertion: %w", err)
	}
	asked, err := json.Marshal(map[string]string{"assertion": assertion})
	if err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimSuffix(audience, "/")+"/api/v1/auth/token", bytes.NewReader(asked))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	answer, err := s.client.Do(request)
	if err != nil {
		return "", fmt.Errorf("asking the audience for an access token: %w", transportCause(err))
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s refused the assertion with status %d", audience, answer.StatusCode)
	}
	var issued struct {
		AccessToken string `json:"accessToken"`
	}
	if err := json.NewDecoder(io.LimitReader(answer.Body, maxReadBytes)).Decode(&issued); err != nil {
		return "", fmt.Errorf("reading the access token from %s: %w", audience, err)
	}
	if issued.AccessToken == "" {
		return "", fmt.Errorf("%s returned no access token", audience)
	}
	return issued.AccessToken, nil
}

// Render fills a body template. Only the declared variables are replaced; a
// name that is not one of them stays as it is written, so a template cannot
// reach for something the event never supplied.
func Render(template string, values map[string]string) (string, error) {
	if strings.TrimSpace(template) == "" {
		return "", nil
	}
	replacements := make([]string, 0, len(variables)*2)
	for _, name := range variables {
		replacements = append(replacements, "{{"+name+"}}", escapeJSONString(values[name]))
	}
	// Replace once: message text containing a placeholder must stay literal.
	rendered := strings.NewReplacer(replacements...).Replace(template)
	if !json.Valid([]byte(rendered)) {
		return "", fmt.Errorf("the rendered body is not JSON")
	}
	return rendered, nil
}

// escapeJSONString prepares a value for the inside of a JSON string, which is where a
// template uses one.
func escapeJSONString(value string) string {
	encoded, _ := json.Marshal(value)
	return string(encoded[1 : len(encoded)-1])
}

// NewStoredSender resolves the current key for each delivery, so activation needs no restart.
func NewStoredSender(resolve func(context.Context) (access.ServiceCredentials, error), issuer string, now func() time.Time) *Sender {
	sender := NewSender(access.ServiceCredentials{}, issuer, now)
	sender.resolve = resolve
	return sender
}
