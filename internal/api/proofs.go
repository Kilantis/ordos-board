package api

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/proof"
)

// Each intent has one current proof, replaced by the next filing.

type proofIntentInput struct {
	Intent string `path:"intent"`
}

type fileProofInput struct {
	Intent string `path:"intent"`
	// Idempotency prevents duplicate filings when a client retries a request.
	Idempotency string          `header:"Idempotency-Key" maxLength:"200"`
	RawBody     json.RawMessage `doc:"The recorded proof, as ordos wrote it."`
}

type proofOutput struct{ Body ProofBody }

// recordedOutput includes the summary and the original, unmodified proof document.
type recordedOutput struct {
	Body struct {
		ProofBody
		Document json.RawMessage `json:"document"`
	}
}

// mountProofs registers the proof filed for each intent.
func (s *Server) mountProofs(group huma.API) {
	mount(group, access.IntentsProofGet, huma.Operation{
		OperationID: "get-intent-proof", Method: http.MethodGet, Path: "/intents/{intent}/proof",
		Summary: "Read an intent's proof",
	}, func(ctx context.Context, in *proofIntentInput) (*recordedOutput, error) {
		one, document, err := s.options.Proofs.Document(ctx, in.Intent)
		if err != nil {
			return nil, s.apiError(ctx, "read the proof", err)
		}
		answer := &recordedOutput{}
		answer.Body.ProofBody = proofBody(one)
		answer.Body.Document = json.RawMessage(document)
		return answer, nil
	})

	mount(group, access.IntentsProofUpdate, huma.Operation{
		OperationID: "file-proof", Method: http.MethodPut, Path: "/intents/{intent}/proof",
		Summary: "File a proof, replacing any previous one", DefaultStatus: http.StatusCreated,
		MaxBodyBytes: proof.MaxDocumentBytes,
		Description:  "The document must identify the intent in the path. The server extracts its summary and stores the original document.",
	}, func(ctx context.Context, in *fileProofInput) (*proofOutput, error) {
		filed, err := s.options.Proofs.File(ctx, in.Intent, in.RawBody, in.Idempotency, s.options.Now())
		if err != nil {
			return nil, s.apiError(ctx, "file the proof", err)
		}
		return &proofOutput{Body: proofBody(filed)}, nil
	})
}
