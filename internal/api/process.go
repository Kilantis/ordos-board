package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/configuration"
	"code.kilantis.com/ordos-board/internal/process"
)

// ProcessBody is the versioned list of configured states.
type ProcessBody struct {
	States []process.State `json:"states"`
	// Version identifies the saved document. Send it back with a PUT; a save
	// built on an older version is refused.
	Version int64  `json:"version"`
	Updated string `json:"updatedAt"`
}

type processOutput struct{ Body ProcessBody }

type saveProcessInput struct {
	Body struct {
		States   []process.State   `json:"states"`
		Reassign map[string]string `json:"reassign,omitempty" doc:"Maps every removed state key to a state in the new definition."`
		Version  int64             `json:"version" doc:"The version the edit was built on."`
	}
}

func (s *Server) mountProcess(group huma.API) {
	mount(group, access.ProcessGet, huma.Operation{
		OperationID: "get-process", Method: http.MethodGet, Path: "/process",
		Summary:     "Read the configured process",
		Description: "Includes the states outside the ordinary sequence.",
	}, func(ctx context.Context, _ *struct{}) (*processOutput, error) {
		current, err := s.options.Configuration.Read(ctx)
		if err != nil {
			return nil, s.apiError(ctx, "read the process", err)
		}
		return &processOutput{Body: processBodyOf(current)}, nil
	})

	mount(group, access.ProcessUpdate, huma.Operation{
		OperationID: "save-process", Method: http.MethodPut, Path: "/process",
		Summary: "Replace the configured process", MaxBodyBytes: 128 * 1024,
		Description: "Replaces the ordered states. Requires the observed version and a reassign target for every removed state.",
	}, func(ctx context.Context, in *saveProcessInput) (*processOutput, error) {
		current, err := s.options.Configuration.Read(ctx)
		if err != nil {
			return nil, s.apiError(ctx, "save the process", err)
		}
		reassign, err := reassignmentFor(current.Process.States, in.Body.States, in.Body.Reassign)
		if err != nil {
			return nil, s.apiError(ctx, "save the process", err)
		}
		current.Process = process.Definition{States: in.Body.States}
		saved, err := s.options.Configuration.Save(ctx, current, in.Body.Version, reassign, s.options.Now())
		if err != nil {
			return nil, s.apiError(ctx, "save the process", err)
		}
		return &processOutput{Body: processBodyOf(saved)}, nil
	})
}

// reassignmentFor requires a valid destination for each removed state.
func reassignmentFor(before, after []process.State, given map[string]string) (map[string]string, error) {
	kept := make(map[string]bool, len(after))
	for _, state := range after {
		kept[state.Key] = true
	}
	reassign := map[string]string{}
	for _, state := range before {
		if kept[state.Key] {
			continue
		}
		to, has := given[state.Key]
		if !has || to == "" {
			return nil, NewErrorf(InvalidArgument,
				"state %s is removed but not covered by reassign; add it or keep the state",
				truncateDiagnostic(state.Key))
		}
		if !kept[to] {
			return nil, NewErrorf(InvalidArgument,
				"reassign for state %s names %s, which is not one of the states being saved",
				truncateDiagnostic(state.Key), truncateDiagnostic(to))
		}
		reassign[state.Key] = to
	}
	return reassign, nil
}

// processBodyOf presents the configured process.
func processBodyOf(current configuration.Configuration) ProcessBody {
	body := ProcessBody{
		States:  current.Process.States,
		Version: current.Version, Updated: moment(current.Updated),
	}
	if body.States == nil {
		body.States = []process.State{}
	}

	return body
}

// changeConfiguration applies and validates an edit, then saves with the version read.
// A concurrent edit returns a conflict.
func (s *Server) changeConfiguration(ctx context.Context, doing string, apply func(*configuration.Configuration) error) error {
	current, err := s.options.Configuration.Read(ctx)
	if err != nil {
		return s.apiError(ctx, doing, err)
	}
	if err := apply(&current); err != nil {
		return s.apiError(ctx, doing, err)
	}
	if _, err := s.options.Configuration.Save(ctx, current, current.Version, nil, s.options.Now()); err != nil {
		return s.apiError(ctx, doing, err)
	}
	return nil
}
