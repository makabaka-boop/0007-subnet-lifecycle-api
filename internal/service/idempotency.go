package service

import (
	"context"
	"database/sql"
	"time"

	"subnet-lifecycle/internal/store"
)

// IdempotencyReplay is the stored response of a previously completed request.
type IdempotencyReplay struct {
	StatusCode int
	Body       []byte
}

// CheckIdempotent looks up a request id previously recorded for the given
// action. When found it returns the stored status and body so the caller can
// replay the exact response without re-executing the business operation.
func (s *Service) CheckIdempotent(requestID, action string, contexts ...context.Context) (IdempotencyReplay, bool, error) {
	if requestID == "" {
		return IdempotencyReplay{}, false, nil
	}
	ctx := operationContext(contexts)
	rec, ok, err := s.store.GetRequest(requestID, ctx)
	if err != nil || !ok {
		return IdempotencyReplay{}, ok, err
	}
	// A request id is only reused for identical actions; a different action
	// reusing the id is treated as a new (conflicting) request.
	if rec.Action != action {
		return IdempotencyReplay{}, false, nil
	}
	return IdempotencyReplay{StatusCode: rec.StatusCode, Body: []byte(rec.ResponseBody)}, true, nil
}

// RecordIdempotent persists the outcome of a completed write so a later
// request carrying the same id is replayed. It is a no-op for empty ids and
// commits atomically: if the id already exists the insert fails and the
// result is discarded (the first writer wins).
func (s *Service) RecordIdempotent(requestID, action string, statusCode int, body []byte, contexts ...context.Context) error {
	if requestID == "" {
		return nil
	}
	ctx := operationContext(contexts)
	return s.txContext(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return s.store.InsertRequest(tx, store.RequestRecord{
			RequestID:    requestID,
			Action:       action,
			StatusCode:   statusCode,
			ResponseBody: string(body),
			CreatedAt:    time.Now().UTC(),
		}, ctx)
	})
}
