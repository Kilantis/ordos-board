package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/discussion"
)

// Topics are brainstorms that can be archived or deleted with their conversations.

type topicsInput struct {
	Search   string `query:"search" maxLength:"200"`
	Archived bool   `query:"archived" doc:"List the brainstorms that have been archived instead of the open ones."`
	Cursor   string `query:"cursor"`
	Limit    int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
}

type topicInput struct {
	Topic string `path:"topic"`
}

type startTopicInput struct {
	Body struct {
		// An explicit ID identifies a fixed discussion, such as roadmap.
		ID      string `json:"id,omitempty" maxLength:"64" pattern:"^[A-Za-z0-9._-]+$"`
		Title   string `json:"title,omitempty" maxLength:"200" doc:"A title. Omit it to have the first message name the brainstorm."`
		Message string `json:"message,omitempty" maxLength:"20000"`
	}
}

type updateTopicInput struct {
	Topic string `path:"topic"`
	Body  struct {
		Title    string `json:"title" minLength:"1" maxLength:"200"`
		Archived bool   `json:"archived"`
	}
}

type topicOutput struct{ Body TopicBody }

type topicsOutput struct {
	Body struct {
		Items []TopicBody `json:"items"`
		Next  string      `json:"next,omitempty"`
	}
}

// mountTopics registers the brainstorms.
func (s *Server) mountTopics(group huma.API) {
	mountReadMarker(s, group, access.TopicsCommentsList, huma.Operation{
		OperationID: "mark-topic-comments-read", Method: http.MethodPost, Path: "/topics/{topic}/comments:markRead",
		Summary: "Mark the topic's current comments as read", DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, caller access.Caller, in *topicInput) (*struct{}, error) {
		thread, err := threadOfTopic(ctx, s, in.Topic)
		if err != nil {
			return nil, err
		}
		now := s.options.Now()
		return nil, s.apiError(ctx, "mark the topic comments read",
			s.options.Discussion.MarkRead(ctx, caller.ID, thread, now, now))
	})

	mount(group, access.TopicsList, huma.Operation{
		OperationID: "list-topics", Method: http.MethodGet, Path: "/topics",
		Summary: "List brainstorms, most recently active first",
	}, func(ctx context.Context, in *topicsInput) (*topicsOutput, error) {
		caller, _ := CallerOf(ctx)
		return s.topicPage(ctx, caller, in)
	})

	mount(group, access.TopicsGet, huma.Operation{
		OperationID: "get-topic", Method: http.MethodGet, Path: "/topics/{topic}",
		Summary: "Read one brainstorm",
	}, func(ctx context.Context, in *topicInput) (*topicOutput, error) {
		caller, _ := CallerOf(ctx)
		topic, err := s.options.Discussion.Topic(ctx, in.Topic)
		if err != nil {
			return nil, s.apiError(ctx, "read the topic", err)
		}
		unread, err := s.options.Discussion.Unread(ctx, caller.ID, discussion.OfTopic, []string{topic.ID})
		if err != nil {
			return nil, s.apiError(ctx, "count the unread messages", err)
		}
		return &topicOutput{Body: topicBody(topic, unread[topic.ID])}, nil
	})

	mount(group, access.TopicsCreate, huma.Operation{
		OperationID: "start-topic", Method: http.MethodPost, Path: "/topics",
		Summary: "Start a brainstorm", DefaultStatus: http.StatusCreated, MaxBodyBytes: 64 * 1024,
		Description: "If title is omitted, the first message supplies the title.",
	}, func(ctx context.Context, in *startTopicInput) (*topicOutput, error) {
		caller, found := CallerOf(ctx)
		if !found {
			return nil, NewError(Forbidden, "a credential is required")
		}
		title := in.Body.Title
		if title == "" {
			title = discussion.TitleOf(in.Body.Message)
		}
		topic, err := s.options.Discussion.StartTopic(ctx, in.Body.ID, title, in.Body.Message,
			discussion.Author{Account: caller.ID, Name: caller.Name, Kind: caller.Kind}, s.options.Now())
		if err != nil {
			return nil, s.apiError(ctx, "start the topic", err)
		}
		return &topicOutput{Body: topicBody(topic, 0)}, nil
	})

	mount(group, access.TopicsUpdate, huma.Operation{
		OperationID: "update-topic", Method: http.MethodPut, Path: "/topics/{topic}",
		Summary: "Rename, archive or restore a brainstorm", MaxBodyBytes: 8192,
	}, func(ctx context.Context, in *updateTopicInput) (*topicOutput, error) {
		caller, _ := CallerOf(ctx)

		topic, err := s.options.Discussion.UpdateTopic(ctx, in.Topic, in.Body.Title, in.Body.Archived, s.options.Now())
		if err != nil {
			return nil, s.apiError(ctx, "update the topic", err)
		}

		unread, err := s.options.Discussion.Unread(ctx, caller.ID, discussion.OfTopic, []string{topic.ID})
		if err != nil {
			return nil, s.apiError(ctx, "count the unread messages", err)
		}
		return &topicOutput{Body: topicBody(topic, unread[topic.ID])}, nil
	})

	mount(group, access.TopicsDelete, huma.Operation{
		OperationID: "delete-topic", Method: http.MethodDelete, Path: "/topics/{topic}",
		Summary: "Delete a brainstorm", DefaultStatus: http.StatusNoContent,
		Description: "Also deletes the topic's comments.",
	}, func(ctx context.Context, in *topicInput) (*struct{}, error) {
		if err := s.options.Discussion.DeleteTopic(ctx, in.Topic); err != nil {
			return nil, s.apiError(ctx, "delete the topic", err)
		}
		return nil, nil
	})
}

func (s *Server) topicPage(ctx context.Context, caller access.Caller, in *topicsInput) (*topicsOutput, error) {
	canReadComments := caller.Holds(access.TopicsCommentsList)
	query := viewQuery("topics", in.Archived, in.Search, canReadComments)
	after, err := decodeCursor(in.Cursor, query)
	if err != nil {
		return nil, err
	}
	found, next, err := s.options.Discussion.TopicPage(ctx, in.Archived, canReadComments, strings.TrimSpace(in.Search), after, in.Limit)
	if err != nil {
		return nil, s.apiError(ctx, "read the brainstorm page", err)
	}
	ids := make([]string, 0, len(found))
	for _, topic := range found {
		ids = append(ids, topic.ID)
	}
	unread, err := s.options.Discussion.Unread(ctx, caller.ID, discussion.OfTopic, ids)
	if err != nil {
		return nil, s.apiError(ctx, "read the unread counts", err)
	}
	var last map[string]discussion.Comment
	if canReadComments {
		last, err = s.options.Discussion.LastComments(ctx, discussion.OfTopic, ids)
		if err != nil {
			return nil, s.apiError(ctx, "read the previews", err)
		}
	}
	answer := &topicsOutput{}
	answer.Body.Items = []TopicBody{}
	answer.Body.Next = encodeCursor(query, next)
	for _, topic := range found {
		body := topicBody(topic, unread[topic.ID])
		body.Preview = last[topic.ID].Text
		answer.Body.Items = append(answer.Body.Items, body)
	}
	return answer, nil
}
