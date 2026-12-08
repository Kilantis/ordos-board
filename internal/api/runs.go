package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/intent"
	"code.kilantis.com/ordos-board/internal/intent/store"
)

// Runs are execution reports published by ordos. These routes store the latest report.

type runsInput struct {
	Search string `query:"search" maxLength:"200" doc:"Match a run ID, intent ID or intent title."`
	Intent string `query:"intent" doc:"Limit the page to one intent's runs."`
	Group  string `query:"group" enum:"intent" doc:"intent: one row per intent, its latest run, instead of one row per report."`
	Cursor string `query:"cursor"`
	Limit  int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
}

type runInput struct {
	Run string `path:"run"`
}

type reportRunInput struct {
	Body RunWrite
}

type updateRunInput struct {
	Run  string `path:"run"`
	Body RunWrite
}

// A RunWrite is what ordos reports about a run.
type RunWrite struct {
	ID       string           `json:"id,omitempty" maxLength:"64" doc:"ordos's identifier for the run. Ignored when updating."`
	Intent   string           `json:"intent" minLength:"1" maxLength:"64"`
	Workflow string           `json:"workflow,omitempty" maxLength:"200"`
	URL      string           `json:"url,omitempty" maxLength:"2000" doc:"Where the run is in ordos."`
	Branch   string           `json:"branch,omitempty" maxLength:"200"`
	Request  string           `json:"request,omitempty" maxLength:"200" doc:"The merge request as the forge names it, such as \"!142 draft\"."`
	Progress *intent.Progress `json:"progress,omitempty"`
	Steps    []intent.Step    `json:"steps,omitempty"`
}

type runOutput struct{ Body RunBody }

type runsOutput struct {
	Body struct {
		Items []RunBody `json:"items"`
		Next  string    `json:"next,omitempty"`
	}
}

// mountRuns registers the reported runs.
func (s *Server) mountRuns(group huma.API) {
	mount(group, access.RunsList, huma.Operation{
		OperationID: "list-runs", Method: http.MethodGet, Path: "/runs",
		Summary:     "List reported runs, most recently reported first",
		Description: "?group=intent returns one row per intent instead: its latest run, with its steps.",
	}, func(ctx context.Context, in *runsInput) (*runsOutput, error) {
		query := viewQuery("runs", in.Intent, in.Group, in.Search)
		position, err := decodeCursor(in.Cursor, query)
		if err != nil {
			return nil, err
		}
		found, next, err := s.options.Intents.ListRuns(ctx, store.RunQuery{
			Intent: in.Intent, Search: in.Search, After: position, Limit: in.Limit,
			LatestPerIntent: in.Group == "intent",
		})
		if err != nil {
			return nil, s.apiError(ctx, "list the runs", err)
		}
		answer := &runsOutput{}
		answer.Body.Items = []RunBody{}
		for _, run := range found {
			answer.Body.Items = append(answer.Body.Items, runBody(run))
		}
		answer.Body.Next = encodeCursor(query, next)
		return answer, nil
	})

	mount(group, access.RunsGet, huma.Operation{
		OperationID: "get-run", Method: http.MethodGet, Path: "/runs/{run}",
		Summary: "Read one reported run",
	}, func(ctx context.Context, in *runInput) (*runOutput, error) {
		run, err := s.options.Intents.GetRun(ctx, in.Run)
		if err != nil {
			return nil, s.apiError(ctx, "read the run", err)
		}
		return &runOutput{Body: runBody(run)}, nil
	})

	mount(group, access.RunsCreate, huma.Operation{
		OperationID: "report-run", Method: http.MethodPost, Path: "/runs",
		Summary: "Report that a run has started", DefaultStatus: http.StatusCreated, MaxBodyBytes: 256 * 1024,
	}, func(ctx context.Context, in *reportRunInput) (*runOutput, error) {
		run, err := s.options.Intents.CreateRun(ctx, runOf(in.Body, in.Body.ID), s.options.Now())
		if err != nil {
			return nil, s.apiError(ctx, "report the run", err)
		}
		return &runOutput{Body: runBody(run)}, nil
	})

	mount(group, access.RunsUpdate, huma.Operation{
		OperationID: "update-run", Method: http.MethodPut, Path: "/runs/{run}",
		Summary: "Report a run's progress", MaxBodyBytes: 256 * 1024,
		Description: "Replaces what the board holds about the run. The board keeps what ordos last said, not a history of what it said before.",
	}, func(ctx context.Context, in *updateRunInput) (*runOutput, error) {
		run, err := s.options.Intents.UpdateRun(ctx, runOf(in.Body, in.Run), s.options.Now())
		if err != nil {
			return nil, s.apiError(ctx, "report the run", err)
		}

		return &runOutput{Body: runBody(run)}, nil
	})
}

// runOf reads a reported run.
func runOf(written RunWrite, id string) intent.Run {
	return intent.Run{
		ID: id, Intent: written.Intent, Workflow: written.Workflow, URL: written.URL,
		Branch: written.Branch, Request: written.Request,
		Progress: written.Progress, Steps: written.Steps,
	}
}
