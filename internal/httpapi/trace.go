package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
)

// requestIDKey is the context key under which the request id travels.
type ctxKey int

const requestIDKey ctxKey = 0

// newRequestID generates a short random id when the client did not supply one.
func newRequestID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "req-" + hex.EncodeToString([]byte{0})
	}
	return "req-" + hex.EncodeToString(b[:])
}

// requestIDFrom extracts the request id, generating one if absent.
func requestIDFrom(r *http.Request) string {
	if v := r.Header.Get("X-Request-ID"); v != "" {
		return v
	}
	return newRequestID()
}

// traceMiddleware guarantees every request carries an X-Request-ID, echoes it
// in the response header and records it in the request context so handlers
// can feed it into change-log rows for cross-request audit tracing.
func traceMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rid := requestIDFrom(r)
		w.Header().Set("X-Request-ID", rid)
		ctx := contextWithRequestID(r, rid)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
