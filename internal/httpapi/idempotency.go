package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"

	"subnet-lifecycle/internal/service"
)

// replayResponse writes a stored idempotency replay verbatim.
func replayResponse(w http.ResponseWriter, replay service.IdempotencyReplay) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(replay.StatusCode)
	_, _ = w.Write(replay.Body)
}

// idempotencyRecordContext keeps request cancellation and deadlines attached
// to the response record written after the business operation completes.
func idempotencyRecordContext(parent context.Context) context.Context {
	if _, ok := parent.Deadline(); !ok {
		return parent
	}

	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	return ctx
}

// idempotentWrite wraps a write-capable handler with request-id replays. When
// the request id has already completed for the given action, the stored
// response is replayed verbatim. Otherwise exec runs (decoding the body and
// invoking the service), its successful JSON outcome is captured and recorded
// for future replays. A non-nil error from exec is written via writeError.
func idempotentWrite(svc *service.Service, action string, exec func(r *http.Request) (int, any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rid := requestID(r)

		if replay, ok, err := svc.CheckIdempotent(rid, action, r.Context()); err != nil {
			writeError(w, err)
			return
		} else if ok {
			replayResponse(w, replay)
			return
		}

		status, body, err := exec(r)
		if err != nil {
			writeError(w, err)
			return
		}

		// Serialize once so the payload can be both written and recorded.
		var buf bytes.Buffer
		_ = json.NewEncoder(&buf).Encode(body)
		payload := buf.Bytes()

		// Recording failure is non-fatal: the write already succeeded.
		recordCtx := idempotencyRecordContext(r.Context())
		_ = svc.RecordIdempotent(rid, action, status, payload, recordCtx)

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		_, _ = w.Write(payload)
	}
}
