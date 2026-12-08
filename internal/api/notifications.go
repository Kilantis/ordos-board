package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/calls"
	"code.kilantis.com/ordos-board/internal/notification"
	notificationStore "code.kilantis.com/ordos-board/internal/notification/store"
)

// Notifications record events and their summaries independently of webhooks.

// pendingKinds defines which unread events make an intent pending.
// It also orders perIntent=top results when kind is omitted: proof, comment,
// then merge request ready for review.
var pendingKinds = []string{calls.OnProofCreated, calls.OnIntentComment, calls.OnRunMergeRequestReady}

type intentNotificationsInput struct {
	Intent string `path:"intent"`
	Cursor string `query:"cursor"`
	Limit  int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
}

type notificationsInput struct {
	Kind      []string `query:"kind" doc:"Limit the page to these event kinds. With perIntent=top, also their priority order."`
	Unread    bool     `query:"unread" doc:"Limit the page to notifications the caller has not read."`
	PerIntent string   `query:"perIntent" enum:"top" doc:"top collapses the page to one row per intent: its highest-priority unread notification."`
	Cursor    string   `query:"cursor"`
	Limit     int      `query:"limit" default:"50" minimum:"1" maximum:"200"`
}

type notificationsOutput struct {
	Body struct {
		Items []NotificationBody `json:"items"`
		Next  string             `json:"next,omitempty"`
	}
}

type markNotificationInput struct {
	Notification string `path:"notification"`
}

type markIntentNotificationsInput struct {
	Intent string `path:"intent"`
}

// mountNotifications registers the notification feed and its markers.
func (s *Server) mountNotifications(group huma.API) {
	mount(group, access.IntentsNotificationsList, huma.Operation{
		OperationID: "list-intent-notifications", Method: http.MethodGet, Path: "/intents/{intent}/notifications",
		Summary: "List an intent's notifications, newest first",
	}, func(ctx context.Context, in *intentNotificationsInput) (*notificationsOutput, error) {
		if _, err := s.options.Intents.Get(ctx, in.Intent); err != nil {
			return nil, s.apiError(ctx, "read the intent", err)
		}
		query := viewQuery("intent-notifications", in.Intent)
		after, err := decodeCursor(in.Cursor, query)
		if err != nil {
			return nil, err
		}
		found, next, err := s.options.Notifications.ForIntent(ctx, in.Intent, after, in.Limit)
		if err != nil {
			return nil, s.apiError(ctx, "read the notifications", err)
		}
		answer := &notificationsOutput{}
		answer.Body.Items = notificationBodies(found)
		answer.Body.Next = encodeCursor(query, next)
		return answer, nil
	})

	mount(group, access.NotificationsList, huma.Operation{
		OperationID: "list-notifications", Method: http.MethodGet, Path: "/notifications",
		Summary: "List notifications",
		Description: "?unread=true&perIntent=top picks one notification per intent: the highest-priority " +
			"unread one, ranked by ?kind's order when supplied.",
	}, func(ctx context.Context, in *notificationsInput) (*notificationsOutput, error) {
		caller, _ := CallerOf(ctx)
		kinds := in.Kind
		if in.PerIntent == "top" && len(kinds) == 0 {
			kinds = pendingKinds
		}
		query := viewQuery("notifications", kinds, in.Unread, in.PerIntent)
		after, err := decodeCursor(in.Cursor, query)
		if err != nil {
			return nil, err
		}
		found, next, err := s.options.Notifications.List(ctx, notificationStore.Query{
			Kinds: kinds, Unread: in.Unread, PerIntentTop: in.PerIntent == "top",
			Account: caller.ID, After: after, Limit: in.Limit,
		})
		if err != nil {
			return nil, s.apiError(ctx, "read the notifications", err)
		}
		answer := &notificationsOutput{}
		answer.Body.Items = notificationBodies(found)
		answer.Body.Next = encodeCursor(query, next)
		return answer, nil
	})

	mountAuthenticated(group, huma.Operation{
		OperationID: "mark-notification-read", Method: http.MethodPost, Path: "/notifications/{notification}:markRead",
		Summary: "Mark a notification as read", DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *markNotificationInput) (*struct{}, error) {
		caller, err := s.requirePermissions(ctx, access.NotificationsList)
		if err != nil {
			return nil, err
		}
		return nil, s.apiError(ctx, "acknowledge the notification",
			s.options.Notifications.MarkRead(ctx, caller.ID, in.Notification, s.options.Now()))
	})

	mountAuthenticated(group, huma.Operation{
		OperationID: "mark-all-notifications-read", Method: http.MethodPost, Path: "/notifications:markRead",
		Summary: "Mark all current notifications as read", DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		caller, err := s.requirePermissions(ctx, access.NotificationsList)
		if err != nil {
			return nil, err
		}
		return nil, s.apiError(ctx, "acknowledge the notifications",
			s.options.Notifications.MarkAllRead(ctx, caller.ID, s.options.Now()))
	})

	mountAuthenticated(group, huma.Operation{
		OperationID: "mark-intent-notifications-read", Method: http.MethodPost, Path: "/intents/{intent}/notifications:markRead",
		Summary: "Mark an intent's current notifications as read", DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *markIntentNotificationsInput) (*struct{}, error) {
		caller, err := s.requirePermissions(ctx, access.IntentsNotificationsList)
		if err != nil {
			return nil, err
		}
		if _, err := s.options.Intents.Get(ctx, in.Intent); err != nil {
			return nil, s.apiError(ctx, "read the intent", err)
		}
		return nil, s.apiError(ctx, "acknowledge the notifications",
			s.options.Notifications.MarkIntentRead(ctx, caller.ID, in.Intent, s.options.Now()))
	})
}

// requirePermissions checks access for actions on the caller's read markers.
func (s *Server) requirePermissions(ctx context.Context, wanted ...access.Permission) (access.Caller, error) {
	caller, found := CallerOf(ctx)
	if !found {
		return access.Caller{}, NewError(Forbidden, "a credential is required")
	}
	for _, want := range wanted {
		if err := s.options.Guard.Check(caller, want); err != nil {
			return access.Caller{}, s.apiError(ctx, "authorize the caller", err)
		}
	}
	return caller, nil
}

func notificationBodies(found []notification.Notification) []NotificationBody {
	items := make([]NotificationBody, 0, len(found))
	for _, one := range found {
		items = append(items, notificationBody(one))
	}
	return items
}
