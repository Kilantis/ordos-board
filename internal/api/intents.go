package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/calls"
	"code.kilantis.com/ordos-board/internal/discussion"
	"code.kilantis.com/ordos-board/internal/intent"
	intentStore "code.kilantis.com/ordos-board/internal/intent/store"
)

// Workflow transitions and priority changes are separate from document edits.

type intentsInput struct {
	Closed string   `query:"closed" enum:"true,false"`
	State  []string `query:"state" doc:"Limit the page to intents in these process states."`
	Search string   `query:"search" maxLength:"200" doc:"Match the identifier, title, short description or summary."`
	Order  string   `query:"order" enum:"priority,updated" default:"priority"`
	// Pending filters by unread proof, comment or merge-request-ready notifications.
	Pending string `query:"pending" enum:"true,false"`
	Cursor  string `query:"cursor"`
	Limit   int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
}

type intentInput struct {
	Intent string `path:"intent"`
}

type writeIntentInput struct {
	Body IntentWrite
}

type updateIntentInput struct {
	IfMatch string `header:"If-Match" doc:"Refuse any other version of the document."`
	Intent  string `path:"intent"`
	Body    IntentWrite
}

// IntentWrite contains the document fields and an optional initial state.
// State is used only during creation.
type IntentWrite struct {
	Title     string           `json:"title" minLength:"1" maxLength:"200"`
	Want      string           `json:"want,omitempty" maxLength:"4000"`
	Short     string           `json:"short,omitempty" maxLength:"4000"`
	State     string           `json:"state,omitempty" doc:"Only when creating. Defaults to the first state of the configured sequence."`
	Points    []intent.Point   `json:"points,omitempty"`
	Document  []intent.Section `json:"document,omitempty"`
	Facts     []intent.Fact    `json:"facts,omitempty"`
	WrittenBy string           `json:"writtenBy,omitempty" maxLength:"200"`
}

// IntentPatch changes only supplied fields. Dependencies replaces the complete
// outgoing dependency set when supplied.
type IntentPatch struct {
	Title     *string          `json:"title,omitempty" minLength:"1" maxLength:"200"`
	Want      *string          `json:"want,omitempty" maxLength:"4000"`
	Short     *string          `json:"short,omitempty" maxLength:"4000"`
	Points    []intent.Point   `json:"points,omitempty"`
	Document  []intent.Section `json:"document,omitempty"`
	Facts     []intent.Fact    `json:"facts,omitempty"`
	WrittenBy *string          `json:"writtenBy,omitempty" maxLength:"200"`
	// Dependencies lists the intents this intent depends on. Omit to preserve the set.
	Dependencies *[]string `json:"dependencies,omitempty"`
}

type patchIntentInput struct {
	IfMatch string `header:"If-Match" doc:"Refuse any other version of the document."`
	Intent  string `path:"intent"`
	Body    IntentPatch
}

type intentOutput struct {
	ETag string `header:"ETag"`
	Body IntentBody
}

type intentsOutput struct {
	Body struct {
		Items []IntentBody `json:"items"`
		Next  string       `json:"next,omitempty"`
		Total int          `json:"total" doc:"How many intents match, after filtering."`
	}
}

// transitionIntentInput changes the workflow state of an open intent.
type transitionIntentInput struct {
	Intent string `path:"intent"`
	Body   struct {
		State string `json:"state" minLength:"1" doc:"The state to move to."`
		From  string `json:"from,omitempty" doc:"The state the caller saw. The change is refused if the intent has moved since."`
	}
}

type reorderInput struct {
	Intent string `path:"intent"`
	Body   struct {
		Position int `json:"position" minimum:"0" doc:"Zero-based position. Values beyond the current list place the intent last."`
	}
}

type dependenciesOutput struct {
	Body struct {
		After  []IntentBody `json:"after" doc:"Intents this intent depends on."`
		Before []IntentBody `json:"before" doc:"Intents that depend on this intent."`
	}
}

// mountIntents registers the work, its lifecycle, its order and its
// dependencies.
func (s *Server) mountIntents(group huma.API) {
	mount(group, access.IntentsList, huma.Operation{
		OperationID: "list-intents", Method: http.MethodGet, Path: "/intents",
		Summary:     "List intents",
		Description: "Defaults to priority order. Filters apply before pagination and determine the total count.",
	}, s.listIntents)

	mount(group, access.IntentsGet, huma.Operation{
		OperationID: "get-intent", Method: http.MethodGet, Path: "/intents/{intent}",
		Summary: "Read an intent with its activity summaries",
	}, func(ctx context.Context, in *intentInput) (*intentOutput, error) {
		one, err := s.options.Intents.Get(ctx, in.Intent)
		if err != nil {
			return nil, s.apiError(ctx, "read the intent", err)
		}
		return s.intentResponse(ctx, one)
	})

	mount(group, access.IntentsCreate, huma.Operation{
		OperationID: "create-intent", Method: http.MethodPost, Path: "/intents",
		Summary: "Write an intent", DefaultStatus: http.StatusCreated, MaxBodyBytes: intent.MaxDocumentBytes,
		Description: "Creates an intent with a server-assigned ID. A title is sufficient; document sections can be added later.",
	}, s.createIntent)

	mount(group, access.IntentsUpdate, huma.Operation{
		OperationID: "update-intent", Method: http.MethodPut, Path: "/intents/{intent}",
		Summary: "Replace an intent's document", MaxBodyBytes: intent.MaxDocumentBytes,
		Description: "Replaces document fields. Use PATCH for dependencies and the lifecycle actions for state or priority changes.",
	}, s.updateIntent)

	mount(group, access.IntentsUpdate, huma.Operation{
		OperationID: "patch-intent", Method: http.MethodPatch, Path: "/intents/{intent}",
		Summary: "Partially edit an intent", MaxBodyBytes: intent.MaxDocumentBytes,
		Description: "Changes supplied fields. The dependencies field replaces the outgoing dependency set.",
	}, s.patchIntent)

	mount(group, access.IntentsClose, huma.Operation{
		OperationID: "close-intent", Method: http.MethodPost, Path: "/intents/{intent}:close",
		Summary: "Close an intent",
	}, func(ctx context.Context, in *intentInput) (*intentOutput, error) {
		one, err := s.options.Intents.Close(ctx, in.Intent, s.options.Now())
		if err != nil {
			return nil, s.apiError(ctx, "close the intent", err)
		}
		return s.intentResponse(ctx, one)
	})
	mount(group, access.IntentsOpen, huma.Operation{
		OperationID: "open-intent", Method: http.MethodPost, Path: "/intents/{intent}:open",
		Summary: "Reopen an intent",
	}, func(ctx context.Context, in *intentInput) (*intentOutput, error) {
		one, err := s.options.Intents.Open(ctx, in.Intent, s.options.Now())
		if err != nil {
			return nil, s.apiError(ctx, "reopen the intent", err)
		}
		return s.intentResponse(ctx, one)
	})

	mount(group, access.IntentsTransition, huma.Operation{
		OperationID: "transition-intent", Method: http.MethodPost, Path: "/intents/{intent}:transition",
		Summary: "Change an open intent's workflow state", MaxBodyBytes: 4096,
		Description: "Closed intents must be reopened before changing their workflow state.",
	}, s.transitionIntent)

	mount(group, access.IntentsReorder, huma.Operation{
		OperationID: "reorder-intent", Method: http.MethodPost, Path: "/intents/{intent}:reorder",
		Summary: "Move an intent's priority position", MaxBodyBytes: 4096,
		Description: "The position refers to the complete priority order, before filtering or pagination.",
	}, func(ctx context.Context, in *reorderInput) (*intentOutput, error) {
		if _, _, err := s.options.Intents.Move(ctx, in.Intent, in.Body.Position, s.options.Now()); err != nil {
			return nil, s.apiError(ctx, "reorder the roadmap", err)
		}
		moved, err := s.options.Intents.Get(ctx, in.Intent)
		if err != nil {
			return nil, s.apiError(ctx, "read the intent", err)
		}
		return s.intentResponse(ctx, moved)
	})

	mount(group, access.IntentsDependenciesList, huma.Operation{
		OperationID: "list-intent-dependencies", Method: http.MethodGet,
		Path: "/intents/{intent}/dependencies", Summary: "Read an intent's dependencies and dependents",
		Description: "Returns this intent's dependencies and the intents that depend on it. Updates replace only this intent's outgoing dependencies.",
	}, s.dependencies)
}

func (s *Server) transitionIntent(ctx context.Context, in *transitionIntentInput) (*intentOutput, error) {
	stored, err := s.options.Intents.Get(ctx, in.Intent)
	if err != nil {
		return nil, s.apiError(ctx, "read the intent", err)
	}
	from := in.Body.From
	if from == "" {
		from = stored.State
	}
	moved, err := s.options.Intents.Transition(ctx, in.Intent, from, in.Body.State, s.options.Now())
	if err != nil {
		return nil, s.apiError(ctx, "change the intent state", err)
	}
	return s.intentResponse(ctx, moved)
}

// listIntents applies filters before pagination and includes activity summaries.
func (s *Server) listIntents(ctx context.Context, in *intentsInput) (*intentsOutput, error) {
	caller, _ := CallerOf(ctx)
	page := intentStore.Page{
		States: in.State, Search: in.Search, Limit: in.Limit,
		Order: intentStore.Order(in.Order),
	}
	if in.Pending != "" {
		pending := in.Pending == "true"
		page.Pending, page.Account = &pending, caller.ID
	}
	if in.Closed != "" {
		closed := in.Closed == "true"
		page.Closed = &closed
	}
	position, err := decodeCursor(in.Cursor, queryOf(page))
	if err != nil {
		return nil, err
	}
	page.After = position
	found, next, err := s.options.Intents.List(ctx, page)
	if err != nil {
		return nil, s.apiError(ctx, "list the intents", err)
	}
	total, err := s.options.Intents.Count(ctx, page)
	if err != nil {
		return nil, s.apiError(ctx, "count the intents", err)
	}
	bodies, err := s.enrichAll(ctx, caller, found)
	if err != nil {
		return nil, err
	}
	answer := &intentsOutput{}
	answer.Body.Items = bodies
	answer.Body.Next = encodeCursor(queryOf(page), next)
	answer.Body.Total = total
	return answer, nil
}

func (s *Server) createIntent(ctx context.Context, in *writeIntentInput) (*intentOutput, error) {
	current, err := s.options.Configuration.Read(ctx)
	if err != nil {
		return nil, s.apiError(ctx, "read the process", err)
	}
	state := in.Body.State
	if state == "" {
		start, configured := current.Process.Initial()
		if !configured {
			return nil, NewError(Conflict, "the configured process has no state to start work in")
		}
		state = start.Key
	}
	one := intent.Intent{
		Title: in.Body.Title, Want: in.Body.Want, State: state, Short: in.Body.Short,
		Points: in.Body.Points, Document: in.Body.Document, Facts: in.Body.Facts,
		WrittenBy: in.Body.WrittenBy,
	}
	if len(one.Document) > 0 && one.WrittenBy == "" {
		caller, _ := CallerOf(ctx)
		one.WrittenBy = caller.Name
	}
	if len(one.Document) > 0 {
		published := s.options.Now().UTC()
		one.Published = &published
	}
	created, err := s.options.Intents.CreateNext(ctx, one, current.IDPrefix, s.options.Now())
	if err != nil {
		return nil, s.apiError(ctx, "write the intent", err)
	}
	return s.intentResponse(ctx, created)
}

func (s *Server) updateIntent(ctx context.Context, in *updateIntentInput) (*intentOutput, error) {
	now := s.options.Now()
	updated, err := s.options.Intents.Edit(ctx, in.Intent, in.IfMatch, func(stored *intent.Intent) {
		stored.Title, stored.Want, stored.Short = in.Body.Title, in.Body.Want, in.Body.Short
		stored.Points, stored.Document, stored.Facts = in.Body.Points, in.Body.Document, in.Body.Facts
		if in.Body.WrittenBy != "" {
			stored.WrittenBy = in.Body.WrittenBy
		}
		if len(stored.Document) > 0 && stored.Published == nil {
			published := now.UTC()
			stored.Published = &published
		}
	}, nil, now)
	if err != nil {
		return nil, s.apiError(ctx, "write the intent", err)
	}
	return s.intentResponse(ctx, updated)
}

// patchIntent applies only the fields supplied. dependencies, when present,
// replaces the complete outgoing set.
func (s *Server) patchIntent(ctx context.Context, in *patchIntentInput) (*intentOutput, error) {
	stored, err := s.options.Intents.Edit(ctx, in.Intent, in.IfMatch, func(stored *intent.Intent) {
		if in.Body.Title != nil {
			stored.Title = *in.Body.Title
		}
		if in.Body.Want != nil {
			stored.Want = *in.Body.Want
		}
		if in.Body.Short != nil {
			stored.Short = *in.Body.Short
		}
		if in.Body.Points != nil {
			stored.Points = in.Body.Points
		}
		if in.Body.Document != nil {
			stored.Document = in.Body.Document
		}
		if in.Body.Facts != nil {
			stored.Facts = in.Body.Facts
		}
		if in.Body.WrittenBy != nil {
			stored.WrittenBy = *in.Body.WrittenBy
		}
		if len(stored.Document) > 0 && stored.Published == nil {
			published := s.options.Now().UTC()
			stored.Published = &published
		}
	}, in.Body.Dependencies, s.options.Now())
	if err != nil {
		return nil, s.apiError(ctx, "edit the intent", err)
	}
	return s.intentResponse(ctx, stored)
}

// dependencies reads both directions and presents each related intent as the
// summary a screen shows.
func (s *Server) dependencies(ctx context.Context, in *intentInput) (*dependenciesOutput, error) {
	if _, err := s.options.Intents.Get(ctx, in.Intent); err != nil {
		return nil, s.apiError(ctx, "read the intent", err)
	}
	after, before, err := s.options.Intents.RelatedIntents(ctx, in.Intent)
	if err != nil {
		return nil, s.apiError(ctx, "read the dependencies", err)
	}
	answer := &dependenciesOutput{}
	answer.Body.After = intentBodies(after)
	answer.Body.Before = intentBodies(before)
	return answer, nil
}

func intentBodies(intents []intent.Intent) []IntentBody {
	found := make([]IntentBody, 0, len(intents))
	for _, one := range intents {
		found = append(found, intentBody(one))
	}
	return found
}

func (s *Server) intentResponse(ctx context.Context, one intent.Intent) (*intentOutput, error) {
	caller, _ := CallerOf(ctx)
	body, err := s.enrich(ctx, caller, one)
	if err != nil {
		return nil, err
	}
	return &intentOutput{ETag: body.ETag, Body: body}, nil
}

// enrich adds one intent's joined summaries: comment count, unread, latest
// proof, latest run and pending status for the caller.
func (s *Server) enrich(ctx context.Context, caller access.Caller, one intent.Intent) (IntentBody, error) {
	bodies, err := s.enrichAll(ctx, caller, []intent.Intent{one})
	if err != nil {
		return IntentBody{}, err
	}
	return bodies[0], nil
}

// enrichAll joins a page's per-row summaries in batches, one query per kind of
// summary rather than one per row.
func (s *Server) enrichAll(ctx context.Context, caller access.Caller, found []intent.Intent) ([]IntentBody, error) {
	bodies := make([]IntentBody, 0, len(found))
	if len(found) == 0 {
		return bodies, nil
	}
	ids := make([]string, 0, len(found))
	for _, one := range found {
		ids = append(ids, one.ID)
	}
	// Comment read status comes from the corresponding notification.
	unread, err := s.options.Notifications.UnreadCounts(ctx, caller.ID, ids, []string{calls.OnIntentComment})
	if err != nil {
		return nil, s.apiError(ctx, "count the unread comments", err)
	}
	counts, err := s.options.Discussion.CountsOf(ctx, discussion.OfIntent, ids)
	if err != nil {
		return nil, s.apiError(ctx, "count the comments", err)
	}
	runs, err := s.options.Intents.LatestRuns(ctx, ids)
	if err != nil {
		return nil, s.apiError(ctx, "read the runs", err)
	}
	proofs, err := s.options.Proofs.OfIntents(ctx, ids)
	if err != nil {
		return nil, s.apiError(ctx, "read the recordings", err)
	}
	pending, err := s.options.Notifications.Unread(ctx, caller.ID, ids, pendingKinds)
	if err != nil {
		return nil, s.apiError(ctx, "read the notifications", err)
	}
	for _, one := range found {
		body := intentBody(one)
		body.Comments = counts[one.ID]
		body.Unread = unread[one.ID]
		if run, reported := runs[one.ID]; reported {
			reportedRun := runBody(run)
			body.Run = &reportedRun
		}
		if recorded, filed := proofs[one.ID]; filed {
			filedProof := proofBody(recorded)
			body.Proof = &filedProof
		}
		body.Pending = pending[one.ID]
		bodies = append(bodies, body)
	}
	return bodies, nil
}

// queryOf describes a page's filters, so a cursor can be refused when it is
// sent with a different query than the one it came from.
func queryOf(page intentStore.Page) string {
	return viewQuery("intents", page.Order, page.Search, page.States, page.Pending, page.Closed, page.Account)
}
