package api

import "context"

type caOutput struct {
	ContentType  string `header:"Content-Type"`
	CacheControl string `header:"Cache-Control"`
	Body         []byte
}

func (s *Server) readCA(_ context.Context, _ *struct{}) (*caOutput, error) {
	if len(s.options.CA) == 0 {
		return nil, NewErrorf(NotFound, "this board has no generated root certificate to distribute")
	}
	return &caOutput{ContentType: "application/x-pem-file", CacheControl: "no-cache", Body: s.options.CA}, nil
}
