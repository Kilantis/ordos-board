package db

import "errors"

// ErrIdempotency means a key already identifies a different creation request.
var ErrIdempotency = errors.New("idempotency key already used for a different request")
