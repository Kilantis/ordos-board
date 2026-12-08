package api

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/discussion"
)

// Uploads stream to a temporary file to measure chunked requests without buffering content in memory.

type objectsInput struct {
	Cursor string `query:"cursor"`
	Limit  int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
}

type objectInput struct {
	Object  string `path:"object"`
	Preview bool   `query:"preview" doc:"Display supported image or video media inline."`
}

type objectOutput struct{ Body discussion.File }

type objectsOutput struct {
	Body struct {
		Items []discussion.File `json:"items"`
		Next  string            `json:"next,omitempty"`
	}
}

// mountObjects registers the uploads and their downloads.
func (s *Server) mountObjects(group huma.API) {
	mount(group, access.ObjectsList, huma.Operation{
		OperationID: "list-objects", Method: http.MethodGet, Path: "/objects",
		Summary: "List uploaded files, most recent first",
	}, func(ctx context.Context, in *objectsInput) (*objectsOutput, error) {
		position, err := decodeCursor(in.Cursor, "objects")
		if err != nil {
			return nil, err
		}
		found, next, err := s.options.Discussion.ListFiles(ctx, position, in.Limit)
		if err != nil {
			return nil, s.apiError(ctx, "list the files", err)
		}
		answer := &objectsOutput{}
		answer.Body.Items = found
		if answer.Body.Items == nil {
			answer.Body.Items = []discussion.File{}
		}
		answer.Body.Next = encodeCursor("objects", next)
		return answer, nil
	})

	mount(group, access.ObjectsMetadataGet, huma.Operation{
		OperationID: "get-object-metadata", Method: http.MethodGet, Path: "/objects/{object}/metadata",
		Summary: "Read a file's metadata",
	}, func(ctx context.Context, in *objectInput) (*objectOutput, error) {
		file, err := s.options.Discussion.File(ctx, in.Object)
		if err != nil {
			return nil, s.apiError(ctx, "read the file", err)
		}
		return &objectOutput{Body: file}, nil
	})

	mount(group, access.ObjectsGet, huma.Operation{
		OperationID: "get-object", Method: http.MethodGet, Path: "/objects/{object}",
		Summary:     "Download a file",
		Description: "Downloads as an attachment by default. preview=true allows supported image and video formats inline.",
	}, s.downloadFile)

	mount(group, access.ObjectsCreate, huma.Operation{
		OperationID: "create-object", Method: http.MethodPost, Path: "/objects",
		Summary: "Upload a file", DefaultStatus: http.StatusCreated, MaxBodyBytes: -1,
		Description: "The body is the file content. X-File-Name supplies its name. The runtime upload limit applies.",
	}, s.uploadFile)

	mount(group, access.ObjectsDelete, huma.Operation{
		OperationID: "delete-object", Method: http.MethodDelete, Path: "/objects/{object}",
		Summary: "Delete a file", DefaultStatus: http.StatusNoContent,
		Description: "Messages that referred to it lose the attachment.",
	}, func(ctx context.Context, in *objectInput) (*struct{}, error) {
		return nil, s.apiError(ctx, "delete the file", s.options.Discussion.DeleteFile(ctx, in.Object))
	})
}

// uploadFileInput carries the content as the body, with the name in a header:
// a filename is a person's text and never a path or a route.
type uploadFileInput struct {
	Name        string `header:"X-File-Name" required:"true" maxLength:"255"`
	ContentType string `header:"Content-Type"`
	Length      int64  `header:"Content-Length"`
	body        io.Reader
}

func (in *uploadFileInput) Resolve(ctx huma.Context) []error {
	in.body = ctx.BodyReader()
	return nil
}

func (s *Server) uploadFile(ctx context.Context, in *uploadFileInput) (*objectOutput, error) {
	caller, found := CallerOf(ctx)
	if !found {
		return nil, NewError(Forbidden, "a credential is required")
	}
	current, err := s.options.Configuration.Read(ctx)
	if err != nil {
		return nil, s.apiError(ctx, "read upload limit", err)
	}
	limit := current.UploadLimit
	if in.Length > limit {
		return nil, NewErrorf(InvalidArgument, "a file may be at most %d bytes", limit)
	}
	temporary, err := os.CreateTemp("", "ordos-board-upload-*")
	if err != nil {
		return nil, s.apiError(ctx, "create upload temporary file", err)
	}
	defer os.Remove(temporary.Name())
	defer temporary.Close()
	size, err := io.Copy(temporary, io.LimitReader(in.body, limit))
	if err != nil {
		return nil, s.apiError(ctx, "receive upload", err)
	}
	extra, err := io.Copy(io.Discard, io.LimitReader(in.body, 1))
	if err != nil {
		return nil, s.apiError(ctx, "receive upload", err)
	}
	if extra > 0 {
		return nil, NewErrorf(InvalidArgument, "a file may be at most %d bytes", limit)
	}
	if _, err := temporary.Seek(0, io.SeekStart); err != nil {
		return nil, s.apiError(ctx, "read upload", err)
	}
	name := path.Base(strings.TrimSpace(in.Name))
	file, err := s.options.Discussion.AddFile(ctx, name, mediaTypeOf(in.ContentType, name), caller.ID,
		size, temporary, s.options.Now())
	if err != nil {
		return nil, s.apiError(ctx, "store the file", err)
	}
	return &objectOutput{Body: file}, nil
}

// downloadFile serves a file's bytes. It is served as an attachment with the
// type it was uploaded with, and never as something the browser should run.
func (s *Server) downloadFile(ctx context.Context, in *objectInput) (*huma.StreamResponse, error) {
	file, content, err := s.options.Discussion.OpenFile(ctx, in.Object)
	if err != nil {
		return nil, s.apiError(ctx, "read the file", err)
	}
	return &huma.StreamResponse{Body: func(writer huma.Context) {
		defer content.Close()
		writer.SetHeader("Content-Type", file.Type)
		writer.SetHeader("Content-Length", fmt.Sprintf("%d", file.Size))
		// The name is quoted and stripped of anything that could end the
		// header: a filename is a caller's text.
		disposition := "attachment"
		if in.Preview && previewType(file.Type) {
			disposition = "inline"
		}
		writer.SetHeader("Content-Disposition", fmt.Sprintf("%s; filename=%q", disposition, headerSafe(file.Name)))
		writer.SetHeader("X-Content-Type-Options", "nosniff")
		if _, err := io.Copy(writer.BodyWriter(), content); err != nil {
			s.options.Log.ErrorContext(ctx, "a download stopped before it finished",
				"file", file.ID, "error", err.Error())
		}
	}}, nil
}

// mediaTypeOf decides what a file is served as. A caller's declared type is
// used when it parses; otherwise the extension decides, and anything unknown is
// served as bytes rather than as something a browser would try to interpret.
func mediaTypeOf(declared, name string) string {
	if declared != "" {
		if parsed, _, err := mime.ParseMediaType(declared); err == nil {
			return parsed
		}
	}
	if byExtension := mime.TypeByExtension(path.Ext(name)); byExtension != "" {
		parsed, _, err := mime.ParseMediaType(byExtension)
		if err == nil {
			return parsed
		}
	}
	return "application/octet-stream"
}

// headerSafe removes what would end a header value or its quoted string.
func headerSafe(value string) string {
	return strings.Map(func(letter rune) rune {
		switch letter {
		case '"', '\\', '\r', '\n':
			return '_'
		}
		if letter < 0x20 {
			return '_'
		}
		return letter
	}, value)
}

// Only passive image and video formats may be displayed inline. HTML and SVG
// remain downloads even when their uploader requests a preview.
func previewType(mediaType string) bool {
	switch mediaType {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "video/mp4", "video/webm":
		return true
	}
	return false
}
