package httpapi

import (
	"encoding/json"
	"net/http"

	"subnet-lifecycle/internal/domain"
)

// writeJSON serializes v as JSON with the given status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// errorBody is the unified error response shape.
type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// writeError maps a domain error to the appropriate HTTP status and body.
func writeError(w http.ResponseWriter, err error) {
	de := domain.AsError(err)
	writeJSON(w, domain.HTTPStatus(de.Code), errorBody{Code: string(de.Code), Message: de.Message})
}
