// Package ordos reads what ordos is executing now, through ordos's public API.
// The board stores nothing it reads here: a caller asks, the board asks ordos,
// and the answer goes back as ordos gave it.
package ordos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"code.kilantis.com/ordos-board/internal/calls"
)

// ElementType is the element type ordos gives the runs the board starts.
const ElementType = "intent"

// Timeout bounds one reading, every page and the token exchange included. The
// interface asks again shortly; waiting longer would only hold its request.
const Timeout = 10 * time.Second

const (
	// pageSize is the most elements ordos returns in one page.
	pageSize = 200
	// maxPages bounds one reading. Past it, the answer says it is incomplete.
	maxPages = 5
	// maxPageBytes bounds what the board reads of one page.
	maxPageBytes = 8 << 20
	// tokenReuse is how long a token is reused. ordos's tokens and the
	// board's federation tokens are short-lived; reusing one for less than
	// their lifetime spares a new one on every reading without presenting an
	// expired one.
	tokenReuse = 2 * time.Minute
)

// ErrNotConfigured reports that the board has no ordos address.
var ErrNotConfigured = errors.New("no ordos address is configured; set it under Configuration → Settings")

// An Unavailable error explains why ordos could not be read. Its text is safe
// to show: it never quotes what ordos answered.
type Unavailable struct{ Problem string }

func (u *Unavailable) Error() string { return u.Problem }

func unavailable(format string, args ...any) *Unavailable {
	return &Unavailable{Problem: fmt.Sprintf(format, args...)}
}

// A Step is one step of a started run's workflow.
type Step struct {
	Name string `json:"name"`
	// State is done, current or pending.
	State string `json:"state"`
}

// A Run is a queued, running or paused run of an intent, as ordos reports it.
type Run struct {
	ID       string `json:"id"`
	Workflow string `json:"workflow"`
	// State is queued, running or paused.
	State string `json:"state"`
	// Step is the current step of a started run.
	Step string `json:"step,omitempty"`
	// Since is when a started run started, or when a queued run was created.
	Since time.Time `json:"since"`
	Steps []Step    `json:"steps,omitempty"`
	// Element is the intent's identifier as ordos normalizes it: lowercase,
	// with other characters than letters and digits read as hyphens.
	Element string `json:"element"`
}

// Active is what ordos is executing for intents.
type Active struct {
	Runs []Run
	// Truncated says more intents had active runs than one reading covers.
	Truncated bool
}

// A TokenSource obtains the bearer credential the board presents to an
// audience with an authentication mode.
type TokenSource func(ctx context.Context, mode calls.Authentication, audience string) (string, error)

// An Identity is how the board identifies itself to ordos: as its service
// account, whose token ordos issues, or through a federation ordos trusts,
// with a token the board signs. Audience is what the token is addressed to.
type Identity struct {
	Mode     calls.Authentication
	Audience string
}

// A Reader reads ordos's active runs with the board's identity.
type Reader struct {
	client *http.Client
	tokens TokenSource
	now    func() time.Time

	mu     sync.Mutex
	cached cachedToken
}

type cachedToken struct {
	identity Identity
	token    string
	until    time.Time
}

// NewReader creates a reader that authenticates with tokens from the source.
// Redirects are refused so the token is never presented elsewhere.
func NewReader(tokens TokenSource, now func() time.Time) *Reader {
	if now == nil {
		now = time.Now
	}
	return &Reader{
		client: &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return errors.New("the endpoint redirected; redirects are not followed")
			},
		},
		tokens: tokens,
		now:    now,
	}
}

// RunURL addresses a run in ordos's interface.
func RunURL(address, run string) string {
	return strings.TrimRight(address, "/") + "/runs/" + url.PathEscape(run)
}

// ActiveRuns reads the queued, running and paused runs of intents from the
// ordos at address. An identity without an audience addresses its token to
// the ordos address. Every error it returns is ErrNotConfigured or an
// *Unavailable.
func (r *Reader) ActiveRuns(ctx context.Context, address string, identity Identity) (Active, error) {
	address = strings.TrimRight(address, "/")
	if address == "" {
		return Active{}, ErrNotConfigured
	}
	if identity.Audience == "" {
		identity.Audience = address
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()

	var active Active
	cursor := ""
	for range maxPages {
		page, err := r.page(ctx, address, identity, cursor)
		if err != nil {
			return Active{}, err
		}
		for _, element := range page.Items {
			if element.Type != ElementType {
				continue
			}
			for _, run := range element.Active {
				active.Runs = append(active.Runs, Run{
					ID: run.ID, Workflow: run.Workflow, State: run.State, Step: run.Step,
					Since: run.Since, Steps: run.Steps, Element: element.ID,
				})
			}
		}
		if page.Next == "" {
			return active, nil
		}
		cursor = page.Next
	}
	active.Truncated = true
	return active, nil
}

// elementPage is the part of ordos's element list the board reads.
type elementPage struct {
	Items []struct {
		Type   string `json:"type"`
		ID     string `json:"id"`
		Active []struct {
			ID       string    `json:"id"`
			Workflow string    `json:"workflow"`
			State    string    `json:"state"`
			Step     string    `json:"step"`
			Since    time.Time `json:"since"`
			Steps    []Step    `json:"steps"`
		} `json:"active"`
	} `json:"items"`
	Next string `json:"next"`
}

// page reads one page of intents with active runs. A token ordos no longer
// accepts is replaced once.
func (r *Reader) page(ctx context.Context, address string, identity Identity, cursor string) (elementPage, error) {
	query := url.Values{
		"elementType": {ElementType},
		"state":       {"queued", "running", "paused"},
		"limit":       {fmt.Sprint(pageSize)},
	}
	if cursor != "" {
		query.Set("cursor", cursor)
	}
	endpoint := address + "/api/v1/elements?" + query.Encode()
	for attempt := 0; ; attempt++ {
		token, err := r.token(ctx, identity)
		if err != nil {
			return elementPage{}, err
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return elementPage{}, unavailable("the ordos address cannot be requested")
		}
		request.Header.Set("Accept", "application/json")
		request.Header.Set("Authorization", "Bearer "+token)
		answer, err := r.client.Do(request)
		if err != nil {
			return elementPage{}, unavailable("ordos could not be reached: %s", calls.TransportProblem(err))
		}
		page, err := readPage(answer, identity)
		if errors.Is(err, errUnauthorized) && attempt == 0 {
			r.forget(token)
			continue
		}
		if errors.Is(err, errUnauthorized) {
			return page, refused(identity)
		}
		return page, err
	}
}

var errUnauthorized = errors.New("ordos refused the board's token")

// refused explains a token ordos does not accept.
func refused(identity Identity) error {
	if identity.Mode == calls.AsFederation {
		return unavailable("ordos does not accept the board's federation token: ordos needs a federation trusting this board's issuer, with %s among its audiences", identity.Audience)
	}
	return unavailable("ordos refused the board's access token")
}

// readPage decodes a page, or explains a refusal without quoting it.
func readPage(answer *http.Response, identity Identity) (elementPage, error) {
	defer answer.Body.Close()
	limited := io.LimitReader(answer.Body, maxPageBytes)
	switch {
	case answer.StatusCode == http.StatusUnauthorized:
		_, _ = io.Copy(io.Discard, limited)
		return elementPage{}, errUnauthorized
	case answer.StatusCode == http.StatusForbidden:
		_, _ = io.Copy(io.Discard, limited)
		who := "the board's service account"
		if identity.Mode == calls.AsFederation {
			who = "the board's federated identity"
		}
		return elementPage{}, unavailable("ordos refused to list elements: %s needs a role granting elements.list", who)
	case answer.StatusCode == http.StatusNotFound:
		_, _ = io.Copy(io.Discard, limited)
		return elementPage{}, unavailable("ordos does not serve its element list at this address")
	case answer.StatusCode != http.StatusOK:
		_, _ = io.Copy(io.Discard, limited)
		return elementPage{}, unavailable("ordos answered with status %d", answer.StatusCode)
	}
	var page elementPage
	if err := json.NewDecoder(limited).Decode(&page); err != nil {
		return elementPage{}, unavailable("ordos's element list could not be read")
	}
	return page, nil
}

// token returns a cached token for the identity, or obtains one.
func (r *Reader) token(ctx context.Context, identity Identity) (string, error) {
	r.mu.Lock()
	cached := r.cached
	r.mu.Unlock()
	now := r.now()
	if cached.identity == identity && cached.token != "" && now.Before(cached.until) {
		return cached.token, nil
	}
	token, err := r.tokens(ctx, identity.Mode, identity.Audience)
	if err != nil {
		if errors.Is(err, calls.ErrNoCredentials) {
			return "", unavailable("%s", calls.ErrNoCredentials.Error())
		}
		return "", unavailable("the board could not obtain an ordos token: %s", oneLine(err.Error()))
	}
	r.mu.Lock()
	r.cached = cachedToken{identity: identity, token: token, until: now.Add(tokenReuse)}
	r.mu.Unlock()
	return token, nil
}

// forget drops a token ordos refused, unless another reading replaced it.
func (r *Reader) forget(token string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cached.token == token {
		r.cached = cachedToken{}
	}
}

// oneLine bounds an explanation to a single short line.
func oneLine(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	const most = 300
	if len(text) > most {
		cut := most
		for cut > 0 && (text[cut]&0xC0) == 0x80 {
			cut--
		}
		text = text[:cut] + "…"
	}
	return text
}
