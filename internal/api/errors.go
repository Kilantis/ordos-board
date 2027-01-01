package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"

	"github.com/danielgtaylor/huma/v2"

	"code.kilantis.com/ordos-board/internal/access"
	accessStore "code.kilantis.com/ordos-board/internal/access/store"
	"code.kilantis.com/ordos-board/internal/calls"
	"code.kilantis.com/ordos-board/internal/configuration"
	"code.kilantis.com/ordos-board/internal/db"
	discussionStore "code.kilantis.com/ordos-board/internal/discussion/store"
	intentStore "code.kilantis.com/ordos-board/internal/intent/store"
	notificationStore "code.kilantis.com/ordos-board/internal/notification/store"
	proofStore "code.kilantis.com/ordos-board/internal/proof/store"
	"code.kilantis.com/ordos-board/internal/storage"
	"code.kilantis.com/ordos-board/internal/validate"
)

// apiError maps domain errors to HTTP errors. Unexpected errors are logged;
// their messages may contain database queries, paths or credentials.
func (s *Server) apiError(ctx context.Context, operation string, err error) error {
	if err == nil {
		return nil
	}
	return translateError(ctx, s.options.Log, operation, err)
}

func translateError(ctx context.Context, log *slog.Logger, operation string, err error) *Failure {
	if err == nil {
		return nil
	}
	var failure *Failure
	if errors.As(err, &failure) {
		return failure
	}
	var permission *access.PermissionError
	if errors.As(err, &permission) {
		return NewError(InsufficientPermission, permission.Error(), WithArgs(Args{"permission": permission.Want.String()}))
	}
	var fields *validate.Errors
	if errors.As(err, &fields) {
		failure := NewError(InvalidArgument, oneLine(fields.Error()))
		for _, field := range fields.Fields {
			WithField(field.Field, "want "+field.Want+", got "+field.Got)(failure)
		}
		return failure
	}
	switch {
	case errors.Is(err, accessStore.ErrBindingCondition), errors.Is(err, accessStore.ErrFederationCondition):
		return NewError(PreconditionRequired, err.Error())
	case errors.Is(err, accessStore.ErrRoleChanged), errors.Is(err, accessStore.ErrBindingChanged), errors.Is(err, accessStore.ErrFederationChanged),
		errors.Is(err, intentStore.ErrIntentChanged):
		return NewError(PreconditionFailed, err.Error())
	case errors.Is(err, db.ErrIdempotency):
		return NewError(Conflict, err.Error())
	case errors.Is(err, db.ErrCursor):
		return NewError(InvalidArgument, "invalid cursor position")
	case errors.Is(err, access.ErrForeignOrigin):
		return NewError(Forbidden, "a change must come from the interface this board serves")
	case errors.Is(err, access.ErrCredentials), errors.Is(err, access.ErrDisabled):
		return NewError(Forbidden, "invalid or expired credentials")
	case errors.Is(err, access.ErrLoginBusy):
		return NewError(RateLimited, "too many sign-in attempts at once; try again shortly", WithRetryAfter(1))
	case errors.Is(err, access.ErrNoIdentity):
		return NewError(NotFound, "no such account, key or session")
	case errors.Is(err, access.ErrIdentityExists):
		return NewError(Conflict, "an account with this identifier already exists")
	case errors.Is(err, access.ErrLastAdministrator):
		return NewError(Conflict, access.ErrLastAdministrator.Error())
	case errors.Is(err, access.ErrInvalidIdentity), errors.Is(err, access.ErrInvalidPrincipal),
		errors.Is(err, configuration.ErrInvalidReassign):
		return NewError(InvalidArgument, err.Error())
	case errors.Is(err, access.ErrNoRole), errors.Is(err, access.ErrNoBinding), errors.Is(err, access.ErrNoFederation):
		return NewError(NotFound, err.Error())
	case errors.Is(err, access.ErrBuiltinRole):
		return NewError(Forbidden, err.Error())
	case errors.Is(err, access.ErrRoleInUse), errors.Is(err, access.ErrBindingExists),
		errors.Is(err, access.ErrFederationExists), errors.Is(err, access.ErrAttributeInUse):
		return NewError(Conflict, err.Error())
	case errors.Is(err, intentStore.ErrNoIntent), errors.Is(err, intentStore.ErrNoRun),
		errors.Is(err, intentStore.ErrNoDependency), errors.Is(err, proofStore.ErrNoProof),
		errors.Is(err, discussionStore.ErrNoComment), errors.Is(err, discussionStore.ErrNoTopic),
		errors.Is(err, discussionStore.ErrNoFile), errors.Is(err, discussionStore.ErrNoProof), errors.Is(err, notificationStore.ErrNoNotification):
		return NewError(NotFound, err.Error())
	case errors.Is(err, intentStore.ErrClosed),
		errors.Is(err, intentStore.ErrIntentExists),
		errors.Is(err, intentStore.ErrRunExists), errors.Is(err, intentStore.ErrDependencyExists),
		errors.Is(err, intentStore.ErrStateChanged), errors.Is(err, intentStore.ErrDependencyCycle),
		errors.Is(err, discussionStore.ErrArchived), errors.Is(err, discussionStore.ErrTopicExists),
		errors.Is(err, configuration.ErrStale),
		errors.Is(err, configuration.ErrStateInUse), errors.Is(err, calls.ErrNoCredentials):
		return NewError(Conflict, err.Error())
	case errors.Is(err, intentStore.ErrUnknownState):
		return NewError(InvalidArgument, err.Error(), WithField("state", err.Error()))
	case errors.Is(err, proofStore.ErrNoIntent), errors.Is(err, proofStore.ErrIntentMismatch):
		return NewError(InvalidArgument, err.Error(), WithField("document.id", err.Error()))
	case errors.Is(err, storage.ErrNotFound):
		return NewError(NotFound, "the recorded document is no longer stored")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		log.InfoContext(ctx, "request cancelled or timed out", "operation", operation, "error", err)
		return NewError(Internal, "the request was cancelled or timed out")
	default:
		log.ErrorContext(ctx, "request failed", "operation", operation, "error", err)
		return NewError(Internal, "failed to "+operation+"; see the server's logs")
	}
}

// installed protects Huma's process-wide error constructor from two servers
// starting at once. It is installed before any route is registered, so the
// generated contract describes the same body the server actually answers with.
var installed sync.Once

// installFormat makes Huma's own parse and validation errors use this format.
func installFormat() {
	installed.Do(func() {
		huma.NewError = func(status int, message string, errs ...error) huma.StatusError {
			failure := failureOf(status, message)
			for _, err := range errs {
				var detail *huma.ErrorDetail
				if errors.As(err, &detail) {
					WithField(detail.Location, detail.Message)(failure)
					continue
				}
				if err != nil {
					WithField("", err.Error())(failure)
				}
			}
			return failure
		}
	})
}

// errorStatuses lists the HTTP errors documented for API routes.
var errorStatuses = []int{
	http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound,
	http.StatusConflict, http.StatusPreconditionFailed, http.StatusPreconditionRequired, http.StatusTooManyRequests, http.StatusInternalServerError,
}
