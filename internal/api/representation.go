package api

import (
	"time"

	"code.kilantis.com/ordos-board/internal/discussion"
	"code.kilantis.com/ordos-board/internal/intent"
	"code.kilantis.com/ordos-board/internal/notification"
	"code.kilantis.com/ordos-board/internal/proof"
)

// Response types combine stored documents with display fields and read markers.

// moment writes a timestamp the way every response writes one: RFC 3339 in UTC.
// An unset time is written as nothing rather than as the year zero.
func moment(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format(time.RFC3339Nano)
}

// momentOf writes an optional timestamp.
func momentOf(at *time.Time) string {
	if at == nil {
		return ""
	}
	return moment(*at)
}

// IntentBody includes the same activity summaries in list and detail responses.
type IntentBody struct {
	ETag     string `json:"etag" doc:"Version of the document fields, for If-Match."`
	Closed   bool   `json:"closed"`
	Position int64  `json:"position"`
	ID       string `json:"id"`
	Title    string `json:"title"`
	Want     string `json:"want"`
	State    string `json:"state" doc:"The key of a configured process state."`
	Short    string `json:"short,omitempty"`
	// Written indicates whether the intent has document sections, independently of its state.
	Written bool `json:"written"`
	// Criteria and Question are extracted from document sections.
	Criteria []string `json:"criteria"`
	Question string   `json:"question,omitempty" doc:"The unresolved question in the document, when there is one."`

	Points    []intent.Point   `json:"points,omitempty"`
	Document  []intent.Section `json:"document,omitempty"`
	Facts     []intent.Fact    `json:"facts,omitempty"`
	WrittenBy string           `json:"writtenBy,omitempty"`
	Published string           `json:"published,omitempty"`

	// Comments and Unread describe the conversation for the caller.
	Comments int `json:"comments"`
	Unread   int `json:"unread"`
	// Proof is the latest recording's summary, when there is one.
	Proof *ProofBody `json:"proof,omitempty"`
	// Run is what ordos last reported about this intent's work.
	Run *RunBody `json:"run,omitempty"`
	// Pending indicates unread proof, comment or merge-request-ready notifications.
	Pending bool `json:"pending"`

	Created string `json:"created"`
	Updated string `json:"updatedAt"`
	Moved   string `json:"moved" doc:"When the intent last changed state."`
}

// intentBody builds the document response. Callers add activity summaries separately.
func intentBody(one intent.Intent) IntentBody {
	criteria := one.Criteria()
	if criteria == nil {
		criteria = []string{}
	}
	return IntentBody{
		ETag:     one.ETag(),
		Position: one.Position, Closed: one.Closed,
		ID: one.ID, Title: one.Title, Want: one.Want, State: one.State, Short: one.Short,
		Written: one.Written(), Criteria: criteria, Question: one.Question(),
		Points: one.Points, Document: one.Document, Facts: one.Facts,
		WrittenBy: one.WrittenBy, Published: momentOf(one.Published),
		Created: moment(one.Created), Updated: moment(one.Updated), Moved: moment(one.Moved),
	}
}

// A RunBody is what ordos reported about one run.
type RunBody struct {
	ID       string           `json:"id"`
	Intent   string           `json:"intent"`
	Workflow string           `json:"workflow,omitempty"`
	URL      string           `json:"url,omitempty" doc:"Where the run is in ordos."`
	Branch   string           `json:"branch,omitempty"`
	Request  string           `json:"request,omitempty" doc:"The merge request as the forge names it."`
	Progress *intent.Progress `json:"progress,omitempty"`
	Steps    []intent.Step    `json:"steps,omitempty"`
	Reported string           `json:"reported"`
}

// runBody presents one reported run.
func runBody(run intent.Run) RunBody {
	return RunBody{
		ID: run.ID, Intent: run.Intent, Workflow: run.Workflow, URL: run.URL,
		Branch: run.Branch, Request: run.Request, Progress: run.Progress,
		Steps: run.Steps, Reported: moment(run.Reported),
	}
}

// ProofBody describes the current proof filing.
type ProofBody struct {
	ID        string          `json:"id"`
	Intent    string          `json:"intent"`
	Title     string          `json:"title"`
	Verdict   proof.Verdict   `json:"verdict"`
	Run       int             `json:"run"`
	Scenarios proof.Scenarios `json:"scenarios"`
	Recorded  string          `json:"recorded"`
}

// proofBody presents the proof filed for an intent.
func proofBody(one proof.Proof) ProofBody {
	return ProofBody{
		ID: one.ID, Intent: one.Intent, Title: one.Title, Verdict: one.Verdict,
		Run: one.Run, Scenarios: one.Scenarios,
		Recorded: moment(one.Recorded),
	}
}

// A CommentBody is one message of a conversation.
type CommentBody struct {
	ID     string            `json:"id"`
	Author discussion.Author `json:"author"`
	Text   string            `json:"text"`
	// Proof identifies the proof filing discussed by this comment.
	Proof  string            `json:"proof,omitempty"`
	Step   string            `json:"step,omitempty" doc:"The workflow step that produced an automated comment."`
	Note   string            `json:"note,omitempty"`
	Files  []discussion.File `json:"files,omitempty"`
	At     string            `json:"at"`
	Edited string            `json:"edited,omitempty"`
	// Mine says whether the caller wrote it. A reply from a workflow step named
	// after somebody is not that person's comment.
	Mine bool `json:"mine"`
}

// commentBody presents one comment for the caller who asked.
func commentBody(comment discussion.Comment, caller string) CommentBody {
	return CommentBody{
		ID: comment.ID, Author: comment.Author, Text: comment.Text, Proof: comment.Context,
		Step: comment.Step, Note: comment.Note, Files: comment.Files,
		At: moment(comment.At), Edited: momentOf(comment.Edited),
		Mine: comment.Author.Account == caller,
	}
}

// A TopicBody is one brainstorm.
type TopicBody struct {
	Preview  string `json:"preview,omitempty"`
	ID       string `json:"id"`
	Title    string `json:"title"`
	Archived bool   `json:"archived"`
	Comments int    `json:"comments"`
	Unread   int    `json:"unread"`
	Created  string `json:"created"`
	Updated  string `json:"updatedAt"`
}

// topicBody presents one topic and how much of it the caller has not read.
func topicBody(topic discussion.Topic, unread int) TopicBody {
	return TopicBody{
		ID: topic.ID, Title: topic.Title, Archived: topic.Archived, Comments: topic.Comments,
		Unread: unread, Created: moment(topic.Created), Updated: moment(topic.Updated),
	}
}

// A NotificationBody is one recorded occurrence of an event.
type NotificationBody struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Intent  string `json:"intent,omitempty"`
	Summary string `json:"summary"`
	At      string `json:"at"`
}

// notificationBody presents one notification.
func notificationBody(one notification.Notification) NotificationBody {
	return NotificationBody{
		ID: one.ID, Kind: one.Kind, Intent: one.Intent, Summary: one.Summary, At: moment(one.At),
	}
}
