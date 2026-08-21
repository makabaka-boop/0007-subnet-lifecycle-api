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

		// The business transaction has already committed and the response is
		// serialized, so the replay row must persist for future byte-identical
		// replays. The record write is therefore detached from the request
		// context: a valid or expired request deadline (or client cancellation)
		// must not turn InsertRequest into context.Canceled and silently drop
		// the row, which would make the next replay re-execute the write and
		// surface a conflict instead of the stored response. Recording failure
		// is otherwise non-fatal: the write already succeeded.
		_ = svc.RecordIdempotent(rid, action, status, payload, context.Background())

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		_, _ = w.Write(payload)
	}
}
