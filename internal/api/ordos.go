package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/calls"
	"code.kilantis.com/ordos-board/internal/configuration"
	"code.kilantis.com/ordos-board/internal/ordos"
)

// The runs ordos is executing now are read from ordos when asked. The board
// stores none of it; reported runs (/runs) are what ordos chose to report.

// OrdosRunsBody is what ordos is executing for intents at the time of the
// request.
type OrdosRunsBody struct {
	// Address is the configured ordos address, empty when none is.
	Address string `json:"address,omitempty" doc:"The ordos address that was read, empty when none is configured."`
	// Problem explains why ordos could not be read. Items is then empty.
	Problem string `json:"problem,omitempty" doc:"Why ordos could not be read. Omitted when it was."`
	// Truncated says ordos had more intents with active runs than one reading covers.
	Truncated bool           `json:"truncated,omitempty" doc:"More intents had active runs than one reading covers."`
	Items     []OrdosRunBody `json:"items" doc:"Queued, running and paused runs of intents, as ordos lists them: started ones first, then queued ones, each oldest first."`
}

// OrdosRunBody is one active run in ordos.
type OrdosRunBody struct {
	ID       string          `json:"id" doc:"ordos's identifier for the run."`
	Workflow string          `json:"workflow"`
	State    string          `json:"state" enum:"queued,running,paused"`
	Step     string          `json:"step,omitempty" doc:"The current step of a started run."`
	Since    string          `json:"since" doc:"When a started run started, or when a queued run was created."`
	Steps    []OrdosStepBody `json:"steps,omitempty" doc:"The workflow's steps for a started run."`
	Element  string          `json:"element" doc:"The element identifier ordos runs it for, such as ord-42."`
	Intent   string          `json:"intent,omitempty" doc:"The intent the element names, omitted when no single intent matches it."`
	Title    string          `json:"title,omitempty" doc:"The intent's title."`
	URL      string          `json:"url" doc:"Where the run is in ordos."`
}

// OrdosStepBody is one step of a started run's workflow in ordos.
type OrdosStepBody struct {
	Name  string `json:"name"`
	State string `json:"state" enum:"done,current,pending"`
}

type ordosRunsOutput struct{ Body OrdosRunsBody }

// mountOrdos registers the routes that read ordos.
func (s *Server) mountOrdos(group huma.API) {
	mount(group, access.RunsList, huma.Operation{
		OperationID: "list-ordos-runs", Method: http.MethodGet, Path: "/ordos/runs",
		Summary:     "List the runs ordos is executing for intents",
		Description: "Reads the queued, running and paused runs from the configured ordos at the time of the request. The board identifies itself as the outgoing calls addressed to that ordos do: through a federation when one of them uses it, as its service account otherwise. When ordos cannot be read, the answer explains why in problem instead of failing.",
	}, func(ctx context.Context, _ *struct{}) (*ordosRunsOutput, error) {
		current, err := s.options.Configuration.Read(ctx)
		if err != nil {
			return nil, s.apiError(ctx, "read the ordos address", err)
		}
		answer := &ordosRunsOutput{}
		answer.Body.Address = current.Connections.OrdosAddress
		answer.Body.Items = []OrdosRunBody{}

		active, err := s.options.Ordos.ActiveRuns(ctx, answer.Body.Address, ordosIdentity(current))
		var problem *ordos.Unavailable
		switch {
		case errors.Is(err, ordos.ErrNotConfigured):
			answer.Body.Problem = err.Error()
			return answer, nil
		case errors.As(err, &problem):
			answer.Body.Problem = problem.Problem
			return answer, nil
		case err != nil:
			return nil, s.apiError(ctx, "read the runs in ordos", err)
		}
		answer.Body.Truncated = active.Truncated

		elements := make([]string, 0, len(active.Runs))
		for _, run := range active.Runs {
			if !slices.Contains(elements, run.Element) {
				elements = append(elements, run.Element)
			}
		}
		intents, err := s.options.Intents.Folded(ctx, elements)
		if err != nil {
			return nil, s.apiError(ctx, "match the runs in ordos to intents", err)
		}
		for _, run := range active.Runs {
			one := OrdosRunBody{
				ID: run.ID, Workflow: run.Workflow, State: run.State, Step: run.Step,
				Since: moment(run.Since), Element: run.Element,
				URL: ordos.RunURL(answer.Body.Address, run.ID),
			}
			for _, step := range run.Steps {
				one.Steps = append(one.Steps, OrdosStepBody{Name: step.Name, State: step.State})
			}
			// Two intents folding to the same element cannot be told apart, so
			// neither is named.
			if matched := intents[run.Element]; len(matched) == 1 {
				one.Intent, one.Title = matched[0].ID, matched[0].Title
			}
			answer.Body.Items = append(answer.Body.Items, one)
		}
		return answer, nil
	})
}

// ordosIdentity is how the board identifies itself to the configured ordos:
// as the outgoing calls addressed to it do. A federation call wins, since
// ordos then trusts this board's own tokens; without one, the board uses its
// service account and addresses the token to ordos.
func ordosIdentity(current configuration.Configuration) ordos.Identity {
	address := strings.TrimRight(current.Connections.OrdosAddress, "/")
	for _, call := range current.Calls {
		if call.Authentication != calls.AsFederation || strings.TrimRight(call.Audience, "/") != address {
			continue
		}
		return ordos.Identity{Mode: calls.AsFederation, Audience: call.Audience}
	}
	return ordos.Identity{Mode: calls.AsService}
}
