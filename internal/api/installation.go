package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/calls"
	"code.kilantis.com/ordos-board/internal/configuration"
)

// Settings, process definitions and webhooks have separate API resources.

// A SettingsBody is what a screen edits outside the process and webhooks.
type SettingsBody struct {
	UploadLimit int64  `json:"uploadLimit"`
	OrdosURL    string `json:"ordosAddress"`
	// IDPrefix is combined with the counter to generate intent IDs.
	IDPrefix string                `json:"idPrefix"`
	APIURL   string                `json:"apiURL" doc:"This board's own configured public origin, for building an absolute URL such as a JWKS endpoint. Empty when unconfigured."`
	Signing  configuration.Signing `json:"signing" doc:"The board's own outgoing credentials. Only public key data is returned."`
	Version  int64                 `json:"version" doc:"Send this back with a save; a save built on an older version is refused."`
	Updated  string                `json:"updatedAt"`
	Triggers []string              `json:"triggers" doc:"The events a webhook can trigger on, besides a process state."`
}

type settingsOutput struct{ Body SettingsBody }

type saveSettingsInput struct {
	Body struct {
		UploadLimit int64  `json:"uploadLimit" minimum:"1" default:"8388608"`
		OrdosURL    string `json:"ordosAddress,omitempty" maxLength:"2000"`
		IDPrefix    string `json:"idPrefix,omitempty" maxLength:"20"`
		Version     int64  `json:"version" doc:"The version the edit was built on."`
	}
}

type webhookInput struct {
	Webhook string `path:"webhook"`
}

type webhookView struct {
	calls.Call
	ETag string `json:"etag"`
}

func viewWebhook(call calls.Call) webhookView {
	// All fields are strings or booleans.
	encoded, _ := json.Marshal(call)
	return webhookView{Call: call, ETag: fmt.Sprintf(`"%x"`, sha256.Sum256(encoded))}
}

// checkWebhookVersion refuses a webhook that changed since expected was read.
// Without it, any version will do.
func checkWebhookVersion(call calls.Call, expected string) error {
	if expected != "" && expected != viewWebhook(call).ETag {
		return NewError(PreconditionFailed, "This webhook changed. Reload it before continuing.")
	}
	return nil
}

type webhookOutput struct {
	ETag string `header:"ETag"`
	Body webhookView
}

func webhookResponse(call calls.Call) *webhookOutput {
	view := viewWebhook(call)
	return &webhookOutput{ETag: view.ETag, Body: view}
}

type deleteWebhookInput struct {
	Webhook string `path:"webhook"`
	IfMatch string `header:"If-Match" doc:"Refuse any other version of the webhook."`
}

type webhooksOutput struct {
	Body struct {
		Items []webhookView `json:"items"`
	}
}

type writeWebhookInput struct {
	Body calls.Call
}

type updateWebhookInput struct {
	IfMatch string `header:"If-Match" doc:"Refuse any other version of the webhook."`
	Webhook string `path:"webhook"`
	Body    calls.Call
}

// A TestBody is what an explicit test of an outgoing call reports back.
type TestBody struct {
	Status  int    `json:"status" doc:"The status the endpoint answered with, or zero when it never answered."`
	Elapsed int    `json:"elapsedMs"`
	Problem string `json:"problem,omitempty" doc:"Why the delivery did not reach an answer."`
}

type testCallInput struct {
	Webhook string `path:"webhook"`
	Body    struct {
		Intent  string `json:"intent,omitempty" maxLength:"64" doc:"Fills {{intent.id}} in the body."`
		Topic   string `json:"topic,omitempty" maxLength:"64" doc:"Fills {{topic.id}}."`
		Comment string `json:"comment,omitempty" maxLength:"64" doc:"Fills {{comment.id}}."`
		Proof   string `json:"proof,omitempty" maxLength:"64" doc:"Fills {{proof.id}}."`
		Run     string `json:"run,omitempty" maxLength:"64" doc:"Fills {{run.id}}."`
		Message string `json:"message,omitempty" maxLength:"20000" doc:"Fills {{message}}."`
	}
}

type testOutput struct{ Body TestBody }

// mountInstallation registers the settings and the outgoing webhooks.
func (s *Server) mountInstallation(group huma.API) {
	s.mountSigning(group)
	s.mountDeliveries(group)
	mount(group, access.SettingsGet, huma.Operation{
		OperationID: "get-settings", Method: http.MethodGet, Path: "/settings",
		Summary: "Read the installation's configuration",
	}, func(ctx context.Context, _ *struct{}) (*settingsOutput, error) {
		current, err := s.options.Configuration.Read(ctx)
		if err != nil {
			return nil, s.apiError(ctx, "read the settings", err)
		}
		return s.settingsResponse(ctx, current)
	})

	mount(group, access.SettingsUpdate, huma.Operation{
		OperationID: "save-settings", Method: http.MethodPut, Path: "/settings",
		Summary: "Save the installation's configuration", MaxBodyBytes: 1024 * 1024,
		Description: "Updates the upload limit, ordos address and intent ID prefix. Requires the current version.",
	}, func(ctx context.Context, in *saveSettingsInput) (*settingsOutput, error) {
		current, err := s.options.Configuration.Read(ctx)
		if err != nil {
			return nil, s.apiError(ctx, "read the settings", err)
		}
		current.UploadLimit = in.Body.UploadLimit
		current.Connections = configuration.Connections{OrdosAddress: in.Body.OrdosURL}
		current.IDPrefix = in.Body.IDPrefix
		saved, err := s.options.Configuration.Save(ctx, current, in.Body.Version, nil, s.options.Now())
		if err != nil {
			return nil, s.apiError(ctx, "save the settings", err)
		}
		return s.settingsResponse(ctx, saved)
	})

	mount(group, access.WebhooksList, huma.Operation{
		OperationID: "list-webhooks", Method: http.MethodGet, Path: "/webhooks",
		Summary: "List the configured outgoing webhooks",
	}, func(ctx context.Context, _ *struct{}) (*webhooksOutput, error) {
		current, err := s.options.Configuration.Read(ctx)
		if err != nil {
			return nil, s.apiError(ctx, "read the webhooks", err)
		}
		answer := &webhooksOutput{}
		answer.Body.Items = make([]webhookView, len(current.Calls))
		for i, call := range current.Calls {
			answer.Body.Items[i] = viewWebhook(call)
		}
		return answer, nil
	})

	mount(group, access.WebhooksGet, huma.Operation{
		OperationID: "get-webhook", Method: http.MethodGet, Path: "/webhooks/{webhook}",
		Summary: "Read one configured webhook",
	}, func(ctx context.Context, in *webhookInput) (*webhookOutput, error) {
		current, err := s.options.Configuration.Read(ctx)
		if err != nil {
			return nil, s.apiError(ctx, "read the webhook", err)
		}
		for _, call := range current.Calls {
			if call.ID == in.Webhook {
				return webhookResponse(call), nil
			}
		}
		return nil, NewErrorf(NotFound, "no webhook is configured as %s", truncateDiagnostic(in.Webhook))
	})

	mount(group, access.WebhooksCreate, huma.Operation{
		OperationID: "create-webhook", Method: http.MethodPost, Path: "/webhooks",
		Summary: "Configure an outgoing webhook", DefaultStatus: http.StatusCreated, MaxBodyBytes: 128 * 1024,
		Description: "Saving a webhook never sends it.",
	}, func(ctx context.Context, in *writeWebhookInput) (*webhookOutput, error) {
		call := in.Body
		err := s.changeConfiguration(ctx, "configure the webhook", func(current *configuration.Configuration) error {
			for _, existing := range current.Calls {
				if existing.ID == call.ID {
					return NewErrorf(Conflict, "a webhook is already configured as %s", truncateDiagnostic(call.ID))
				}
			}
			current.Calls = append(current.Calls, call)
			return nil
		})
		if err != nil {
			return nil, err
		}
		return webhookResponse(call), nil
	})

	mount(group, access.WebhooksUpdate, huma.Operation{
		OperationID: "update-webhook", Method: http.MethodPut, Path: "/webhooks/{webhook}",
		Summary: "Change a configured webhook", MaxBodyBytes: 128 * 1024,
	}, func(ctx context.Context, in *updateWebhookInput) (*webhookOutput, error) {
		call := in.Body
		call.ID = in.Webhook
		err := s.changeConfiguration(ctx, "change the webhook", func(current *configuration.Configuration) error {
			for at := range current.Calls {
				if current.Calls[at].ID == in.Webhook {
					if err := checkWebhookVersion(current.Calls[at], in.IfMatch); err != nil {
						return err
					}
					current.Calls[at] = call
					return nil
				}
			}
			return NewErrorf(NotFound, "no webhook is configured as %s", truncateDiagnostic(in.Webhook))
		})
		if err != nil {
			return nil, err
		}
		return webhookResponse(call), nil
	})

	mount(group, access.WebhooksDelete, huma.Operation{
		OperationID: "delete-webhook", Method: http.MethodDelete, Path: "/webhooks/{webhook}",
		Summary: "Remove a configured webhook", DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *deleteWebhookInput) (*struct{}, error) {
		return nil, s.changeConfiguration(ctx, "remove the webhook", func(current *configuration.Configuration) error {
			kept := make([]calls.Call, 0, len(current.Calls))
			for _, call := range current.Calls {
				if call.ID != in.Webhook {
					kept = append(kept, call)
				} else if err := checkWebhookVersion(call, in.IfMatch); err != nil {
					return err
				}
			}
			if len(kept) == len(current.Calls) {
				return NewErrorf(NotFound, "no webhook is configured as %s", truncateDiagnostic(in.Webhook))
			}
			current.Calls = kept
			return nil
		})
	})

	mount(group, access.WebhooksTest, huma.Operation{
		OperationID: "test-webhook", Method: http.MethodPost, Path: "/webhooks/{webhook}:test",
		Summary: "Test a configured webhook", MaxBodyBytes: 64 * 1024,
		Description: "Sends the configured request, even when the webhook is disabled. Requires webhooks.test.",
	}, func(ctx context.Context, in *testCallInput) (*testOutput, error) {
		current, err := s.options.Configuration.Read(ctx)
		if err != nil {
			return nil, s.apiError(ctx, "read the webhook", err)
		}
		for _, call := range current.Calls {
			if call.ID != in.Webhook {
				continue
			}
			delivery, err := s.options.Sender.Send(ctx, call, map[string]string{
				calls.VariableIntent:  in.Body.Intent,
				calls.VariableTopic:   in.Body.Topic,
				calls.VariableMessage: in.Body.Message,
				calls.VariableComment: in.Body.Comment,
				calls.VariableProof:   in.Body.Proof,
				calls.VariableRun:     in.Body.Run,
			})
			if err != nil {
				return nil, s.apiError(ctx, "send the webhook", err)
			}
			return &testOutput{Body: TestBody{
				Status: delivery.Status, Elapsed: int(delivery.Elapsed / time.Millisecond),
				Problem: delivery.Problem,
			}}, nil
		}
		return nil, NewErrorf(NotFound, "no webhook is configured as %s", truncateDiagnostic(in.Webhook))
	})
}

// settingsResponse presents the configuration, with the board's own public
// signing metadata and the events a webhook can trigger on.
func (s *Server) settingsResponse(ctx context.Context, current configuration.Configuration) (*settingsOutput, error) {
	body := SettingsBody{
		UploadLimit: current.UploadLimit, OrdosURL: current.Connections.OrdosAddress, IDPrefix: current.IDPrefix,
		APIURL:  s.options.APIURL,
		Signing: s.options.Signing, Version: current.Version, Updated: moment(current.Updated),
		Triggers: calls.Events(),
	}
	if s.options.SigningKeys != nil {
		signing, err := s.options.SigningKeys.Public(ctx)
		if err != nil {
			return nil, s.apiError(ctx, "read outgoing signing key", err)
		}
		body.Signing = signing
	}
	return &settingsOutput{Body: body}, nil
}
