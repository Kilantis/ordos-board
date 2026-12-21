package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/calls"
	"code.kilantis.com/ordos-board/internal/discussion"
	discussionStore "code.kilantis.com/ordos-board/internal/discussion/store"
)

// Proof comments belong to the intent conversation and identify the proof filing.

type conversationInput struct {
	Intent    string `path:"intent"`
	Search    string `query:"search" maxLength:"200"`
	Direction string `query:"direction" default:"asc" enum:"asc,desc" doc:"asc reads oldest first, desc reads most recent first."`
	Cursor    string `query:"cursor"`
	Limit     int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
}

type topicConversationInput struct {
	Topic     string `path:"topic"`
	Search    string `query:"search" maxLength:"200"`
	Direction string `query:"direction" default:"asc" enum:"asc,desc"`
	Cursor    string `query:"cursor"`
	Limit     int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
}

// CommentWrite contains comment text, attachments and optional workflow metadata.
type CommentWrite struct {
	Text string `json:"text" minLength:"1" maxLength:"20000"`
	// Files contains the IDs of uploaded attachments.
	Files []string `json:"files,omitempty" maxItems:"20"`
	// Step and Note describe an automated comment: which workflow step wrote it
	// and what it was doing.
	Step string `json:"step,omitempty" maxLength:"200"`
	Note string `json:"note,omitempty" maxLength:"4000"`
}

type writeCommentInput struct {
	Intent      string `path:"intent"`
	Idempotency string `header:"Idempotency-Key" maxLength:"200"`
	Body        struct {
		CommentWrite
		Proof string `json:"proof,omitempty" maxLength:"200" doc:"ID of the current proof filing discussed by this comment."`
	}
}

type writeTopicCommentInput struct {
	Topic       string `path:"topic"`
	Idempotency string `header:"Idempotency-Key" maxLength:"200"`
	Body        CommentWrite
}

// Comment mutations verify that the comment belongs to the parent in the path.
type commentInput struct {
	Parent  string `path:"parent"`
	Comment string `path:"comment"`
}

type editCommentInput struct {
	Parent  string `path:"parent"`
	Comment string `path:"comment"`
	Body    struct {
		Text string `json:"text" minLength:"1" maxLength:"20000"`
	}
}

type commentOutput struct{ Body CommentBody }

type conversationOutput struct {
	Body struct {
		Items  []CommentBody `json:"items"`
		Next   string        `json:"next,omitempty"`
		Unread int           `json:"unread" doc:"Unread count for the entire conversation, independent of filters and pagination."`
	}
}

// mountDiscussion registers the conversations and the brainstorms.
func (s *Server) mountDiscussion(group huma.API) {
	mount(group, access.IntentsCommentsList, huma.Operation{
		OperationID: "list-intent-comments", Method: http.MethodGet, Path: "/intents/{intent}/comments",
		Summary: "Read an intent's conversation",
	}, func(ctx context.Context, in *conversationInput) (*conversationOutput, error) {
		if _, err := s.options.Intents.Get(ctx, in.Intent); err != nil {
			return nil, s.apiError(ctx, "read the intent", err)
		}
		return s.conversation(ctx, discussion.Thread{About: discussion.OfIntent, ID: in.Intent}, in.Intent, in.Search, in.Direction, in.Cursor, in.Limit)
	})

	mount(group, access.TopicsCommentsList, huma.Operation{
		OperationID: "list-topic-comments", Method: http.MethodGet, Path: "/topics/{topic}/comments",
		Summary: "Read a brainstorm's conversation",
	}, func(ctx context.Context, in *topicConversationInput) (*conversationOutput, error) {
		if _, err := s.options.Discussion.Topic(ctx, in.Topic); err != nil {
			return nil, s.apiError(ctx, "read the topic", err)
		}
		return s.conversation(ctx, discussion.Thread{About: discussion.OfTopic, ID: in.Topic}, "", in.Search, in.Direction, in.Cursor, in.Limit)
	})

	for _, parent := range []struct {
		name, path     string
		update, delete access.Permission
		thread         func(context.Context, *Server, string) (discussion.Thread, error)
	}{
		{"intent", "/intents/{parent}/comments/{comment}", access.IntentsCommentsUpdate, access.IntentsCommentsDelete, threadOfIntent},
		{"topic", "/topics/{parent}/comments/{comment}", access.TopicsCommentsUpdate, access.TopicsCommentsDelete, threadOfTopic},
	} {
		mount(group, parent.update, huma.Operation{
			OperationID: "edit-" + parent.name + "-comment", Method: http.MethodPut, Path: parent.path,
			Summary: "Edit comment text", MaxBodyBytes: 64 * 1024,
		}, func(ctx context.Context, in *editCommentInput) (*commentOutput, error) {
			caller, _ := CallerOf(ctx)
			_, err := s.commentForParent(ctx, in.Comment, in.Parent, parent.thread)
			if err != nil {
				return nil, err
			}
			edited, err := s.options.Discussion.Edit(ctx, in.Comment, in.Body.Text, s.options.Now())
			if err != nil {
				return nil, s.apiError(ctx, "edit the comment", err)
			}
			return &commentOutput{Body: commentBody(edited, caller.ID)}, nil
		})

		mount(group, parent.delete, huma.Operation{
			OperationID: "delete-" + parent.name + "-comment", Method: http.MethodDelete, Path: parent.path,
			Summary: "Delete a comment", DefaultStatus: http.StatusNoContent,
		}, func(ctx context.Context, in *commentInput) (*struct{}, error) {
			if _, err := s.commentForParent(ctx, in.Comment, in.Parent, parent.thread); err != nil {
				return nil, err
			}
			return nil, s.apiError(ctx, "delete the comment", s.options.Discussion.Delete(ctx, in.Comment))
		})
	}

	mount(group, access.IntentsCommentsCreate, huma.Operation{
		OperationID: "write-intent-comment", Method: http.MethodPost, Path: "/intents/{intent}/comments",
		Summary: "Add an intent comment", DefaultStatus: http.StatusCreated, MaxBodyBytes: 64 * 1024,
		Description: "An optional proof field tags the comment as being about a specific proof filing.",
	}, func(ctx context.Context, in *writeCommentInput) (*commentOutput, error) {
		if _, err := s.options.Intents.Get(ctx, in.Intent); err != nil {
			return nil, s.apiError(ctx, "read the intent", err)
		}
		return s.writeComment(ctx, discussion.Thread{About: discussion.OfIntent, ID: in.Intent}, in.Body.Proof, in.Body.CommentWrite, in.Idempotency)
	})

	mount(group, access.TopicsCommentsCreate, huma.Operation{
		OperationID: "write-topic-comment", Method: http.MethodPost, Path: "/topics/{topic}/comments",
		Summary: "Add a brainstorm comment", DefaultStatus: http.StatusCreated, MaxBodyBytes: 64 * 1024,
	}, func(ctx context.Context, in *writeTopicCommentInput) (*commentOutput, error) {
		return s.writeComment(ctx, discussion.Thread{About: discussion.OfTopic, ID: in.Topic}, "", in.Body, in.Idempotency)
	})

	s.mountTopics(group)
}

// commentForParent reads a comment and verifies its parent conversation.
func (s *Server) commentForParent(ctx context.Context, id, parent string,
	resolveThread func(context.Context, *Server, string) (discussion.Thread, error)) (discussion.Comment, error) {
	thread, err := resolveThread(ctx, s, parent)
	if err != nil {
		return discussion.Comment{}, err
	}
	comment, err := s.options.Discussion.Comment(ctx, id)
	if err != nil {
		return discussion.Comment{}, s.apiError(ctx, "read the comment", err)
	}
	if comment.Thread != thread {
		return discussion.Comment{}, NewErrorf(NotFound,
			"the comment %s does not belong to %s", truncateDiagnostic(id), truncateDiagnostic(parent))
	}
	return comment, nil
}

// threadOfIntent is the conversation about one piece of work.
func threadOfIntent(ctx context.Context, s *Server, id string) (discussion.Thread, error) {
	if _, err := s.options.Intents.Get(ctx, id); err != nil {
		return discussion.Thread{}, s.apiError(ctx, "read the intent", err)
	}
	return discussion.Thread{About: discussion.OfIntent, ID: id}, nil
}

// threadOfTopic is a brainstorm's own conversation.
func threadOfTopic(ctx context.Context, s *Server, id string) (discussion.Thread, error) {
	if _, err := s.options.Discussion.Topic(ctx, id); err != nil {
		return discussion.Thread{}, s.apiError(ctx, "read the topic", err)
	}
	return discussion.Thread{About: discussion.OfTopic, ID: id}, nil
}

// conversation returns a page of comments and the caller's unread count.
// Intent comment counts use notification read markers.
func (s *Server) conversation(ctx context.Context, thread discussion.Thread, intentID, search, direction, encoded string, limit int) (*conversationOutput, error) {
	caller, _ := CallerOf(ctx)
	query := viewQuery("comments", string(thread.About), thread.ID, search, direction)
	position, err := decodeCursor(encoded, query)
	if err != nil {
		return nil, err
	}
	comments, next, err := s.options.Discussion.Conversation(ctx, thread, discussionStore.ConversationQuery{
		Search: search, Direction: direction, After: position, Limit: limit,
	})
	if err != nil {
		return nil, s.apiError(ctx, "read the conversation", err)
	}
	answer := &conversationOutput{}
	answer.Body.Items = []CommentBody{}
	for _, comment := range comments {
		answer.Body.Items = append(answer.Body.Items, commentBody(comment, caller.ID))
	}
	answer.Body.Next = encodeCursor(query, next)
	if intentID != "" {
		unread, err := s.options.Notifications.UnreadCounts(ctx, caller.ID, []string{intentID}, []string{calls.OnIntentComment})
		if err != nil {
			return nil, s.apiError(ctx, "count the unread comments", err)
		}
		answer.Body.Unread = unread[intentID]
	} else {
		unread, err := s.options.Discussion.Unread(ctx, caller.ID, thread.About, []string{thread.ID})
		if err != nil {
			return nil, s.apiError(ctx, "count the unread comments", err)
		}
		answer.Body.Unread = unread[thread.ID]
	}
	return answer, nil
}

// writeComment stores a comment under the authenticated author and records a
// notification of it.
func (s *Server) writeComment(ctx context.Context, thread discussion.Thread, proofID string, written CommentWrite, idempotency string) (*commentOutput, error) {
	caller, found := CallerOf(ctx)
	if !found {
		return nil, NewError(Forbidden, "a credential is required")
	}
	comment := discussion.Comment{
		Thread: thread,
		Author: discussion.Author{Account: caller.ID, Name: caller.Name, Kind: caller.Kind},
		Text:   written.Text, Context: proofID, Step: written.Step, Note: written.Note,
	}
	stored, err := s.options.Discussion.Write(ctx, comment, written.Files, idempotency, s.options.Now())
	if err != nil {
		return nil, s.apiError(ctx, "write the comment", err)
	}

	return &commentOutput{Body: commentBody(stored, caller.ID)}, nil
}
