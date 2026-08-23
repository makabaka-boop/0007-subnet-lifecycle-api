package httpapi

import (
	"context"
	"net/http"
)

func contextWithRequestID(r *http.Request, rid string) context.Context {
	return context.WithValue(r.Context(), requestIDKey, rid)
}

// requestID returns the request id stored in the request context, falling
// back to the X-Request-ID header for compatibility with direct handler tests.
func requestID(r *http.Request) string {
	if v, ok := r.Context().Value(requestIDKey).(string); ok && v != "" {
		return v
	}
	if v := r.Header.Get("X-Request-ID"); v != "" {
		return v
	}
	return ""
}
