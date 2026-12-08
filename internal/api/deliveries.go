package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"code.kilantis.com/ordos-board/internal/access"
	callStore "code.kilantis.com/ordos-board/internal/calls/store"
)

// DeliverWebhooks runs until cancellation. The caller waits for it before
// closing the database. Unfinished deliveries remain available after restart.
func (s *Server) DeliverWebhooks(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		processed, err := s.options.Deliveries.ProcessNext(ctx, s.options.Sender, time.Now())
		if err != nil && ctx.Err() == nil {
			s.options.Log.ErrorContext(ctx, "deliver webhook", "error", err)
		}
		if processed && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

type deliveriesInput struct {
	Cursor string `query:"cursor"`
	Limit  int    `query:"limit" default:"25" minimum:"1" maximum:"200"`
}
type deliveriesOutput struct {
	Body struct {
		Items []callStore.Delivery `json:"items"`
		Next  string               `json:"next,omitempty"`
	}
}

func (s *Server) mountDeliveries(group huma.API) {
	mount(group, access.WebhooksDeliveriesList, huma.Operation{
		OperationID: "list-webhook-deliveries", Method: http.MethodGet, Path: "/webhooks/deliveries",
		Summary: "List webhook delivery attempts, across every webhook",
	}, func(ctx context.Context, in *deliveriesInput) (*deliveriesOutput, error) {
		after, err := decodeCursor(in.Cursor, "webhook-deliveries")
		if err != nil {
			return nil, err
		}
		items, next, err := s.options.Deliveries.List(ctx, after, in.Limit)
		if err != nil {
			return nil, s.apiError(ctx, "read webhook deliveries", err)
		}
		out := &deliveriesOutput{}
		out.Body.Items = items
		out.Body.Next = encodeCursor("webhook-deliveries", next)
		return out, nil
	})
	mount(group, access.WebhooksDeliveriesRetry, huma.Operation{
		OperationID: "retry-webhook-delivery", Method: http.MethodPost, Path: "/webhooks/deliveries/{delivery}:retry",
		Summary: "Retry a failed webhook delivery", DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *struct {
		Delivery string `path:"delivery"`
	}) (*struct{}, error) {
		err := s.options.Deliveries.Retry(ctx, in.Delivery, s.options.Now())
		if errors.Is(err, sql.ErrNoRows) {
			return nil, NewError(Conflict, "Only failed deliveries can be retried")
		}
		if err != nil {
			return nil, s.apiError(ctx, "retry webhook", err)
		}
		return nil, nil
	})
}
