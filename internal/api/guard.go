package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/federation"
)

// Where credentials and the browser's origin arrive.
const (
	authorizationHeader = "Authorization"
	originHeader        = "Origin"
	csrfHeader          = "X-CSRF-Token"
	bearerScheme        = "Bearer "
)

// callerKey keeps the authenticated caller out of the way of other packages'
// context values.
type contextKey int

const callerKey contextKey = iota

// CallerOf returns the account authenticated by middleware.
func CallerOf(ctx context.Context) (access.Caller, bool) {
	caller, found := ctx.Value(callerKey).(access.Caller)
	return caller, found
}

// authorize authenticates requests and checks route permissions.
// Browser mutations also require CSRF and origin checks.
func (s *Server) authorize(ctx huma.Context, next func(huma.Context)) {
	caller, err := s.identify(ctx)
	if err != nil {
		writeAPIError(ctx, translateError(ctx.Context(), s.options.Log, "authenticate the caller", err))
		return
	}
	if want, declared := ctx.Operation().Metadata[permissionKey].(access.Permission); declared {
		if err := s.options.Guard.Check(caller, want); err != nil {
			writeAPIError(ctx, translateError(ctx.Context(), s.options.Log, "authorize the caller", err))
			return
		}
	} else if changes(ctx.Method()) && caller.AuthMethod == access.BySession {
		// A route with no permission still changes something for the account
		// that owns it, so the origin check applies to it too.
		if err := s.options.Guard.CheckOrigin(caller.Origin); err != nil {
			writeAPIError(ctx, translateError(ctx.Context(), s.options.Log, "authorize the caller", err))
			return
		}
	}
	next(huma.WithValue(ctx, callerKey, caller))
}

// identify resolves the credential the request carries. A bearer credential
// is routed once, from its shape alone, and never revisited after: a value
// that parses as a three-segment compact JWS is a federation candidate
// exclusively (an expired or invalid one fails as itself, with no
// fallthrough to the opaque-token path); anything else is ordos-board's own opaque
// access token exclusively.
func (s *Server) identify(ctx huma.Context) (access.Caller, error) {
	if presented := bearerOf(ctx.Header(authorizationHeader)); presented != "" {
		var caller access.Caller
		var err error
		if federation.LooksLikeJWS(presented) {
			caller, err = s.federation.Verify(ctx.Context(), presented, s.options.Now())
		} else {
			caller, err = s.options.Accounts.AuthenticateToken(ctx.Context(), presented, s.options.Now())
		}
		if err != nil {
			return access.Caller{}, err
		}
		caller.Origin = ctx.Header(originHeader)
		return caller, nil
	}
	// A session answer is never cached: it is about who is asking.
	ctx.SetHeader("Cache-Control", "no-store")
	cookie, err := (&http.Request{Header: http.Header{"Cookie": []string{ctx.Header("Cookie")}}}).Cookie(sessionCookie)
	if err != nil {
		return access.Caller{}, NewError(Forbidden, "a credential is required")
	}
	caller, err := s.options.Accounts.AuthenticateSession(ctx.Context(), cookie.Value,
		ctx.Header(csrfHeader), changes(ctx.Method()), s.options.Now())
	if err != nil {
		return access.Caller{}, err
	}
	caller.Origin = ctx.Header(originHeader)
	return caller, nil
}

// bearerOf reads a bearer credential. The scheme is matched without regard to
// case, as HTTP authentication requires; another scheme carries no credential
// this board understands.
func bearerOf(header string) string {
	if len(header) < len(bearerScheme) || !strings.EqualFold(header[:len(bearerScheme)], bearerScheme) {
		return ""
	}
	return strings.TrimSpace(header[len(bearerScheme):])
}

// writeAPIError preserves the structured error body in middleware responses.
func writeAPIError(ctx huma.Context, failure *Failure) {
	ctx.SetHeader("Content-Type", "application/json")
	ctx.SetStatus(failure.GetStatus())
	// A response that cannot be written cannot be repaired by writing another.
	_ = json.NewEncoder(ctx.BodyWriter()).Encode(failure)
}

// writeFailure answers outside Huma, for the router's own refusals.
func writeFailure(w http.ResponseWriter, failure *Failure) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(failure.GetStatus())
	_ = json.NewEncoder(w).Encode(failure)
}

// recovering turns a panic into an internal failure and a stack in the log. It
// wraps the router rather than the API, so it also covers routes that never
// reach a handler.
//
// A panic before the response started gets an error answer with the headers
// set before the handler ran, not the interrupted response's. After the
// response started, the status and part of the body are already sent, so the
// connection is aborted instead.
func recovering(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			before := w.Header().Clone()
			tracked := &startTracker{ResponseWriter: w}
			defer func() {
				panicked := recover()
				if panicked == nil {
					return
				}
				log.LogAttrs(r.Context(), slog.LevelError, "a request panicked",
					slog.String("method", r.Method), slog.String("path", r.URL.Path),
					slog.Any("error", panicked), slog.String("stack", string(debug.Stack())))
				if tracked.started {
					panic(http.ErrAbortHandler)
				}
				header := w.Header()
				clear(header)
				for name, values := range before {
					header[name] = values
				}
				writeFailure(w, NewError(Internal, "the request failed; see the server's logs"))
			}()
			next.ServeHTTP(tracked, r)
		})
	}
}

// startTracker records whether a response has started.
type startTracker struct {
	http.ResponseWriter
	started bool
}

func (t *startTracker) WriteHeader(status int) {
	// Informational answers such as 103 Early Hints do not start the response.
	if status >= 200 {
		t.started = true
	}
	t.ResponseWriter.WriteHeader(status)
}

func (t *startTracker) Write(body []byte) (int, error) {
	t.started = true
	return t.ResponseWriter.Write(body)
}

// FlushError keeps ResponseController from bypassing response tracking.
func (t *startTracker) FlushError() error {
	t.started = true
	return http.NewResponseController(t.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController reach the server's writer.
func (t *startTracker) Unwrap() http.ResponseWriter { return t.ResponseWriter }
