package httpapi

import (
	"encoding/json"
	"errors"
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
	de := normalizeHTTPError(err)
	writeJSON(w, domain.HTTPStatus(de.Code), errorBody{Code: string(de.Code), Message: de.Message})
}

// normalizeHTTPError resolves wrapped domain errors before selecting an HTTP
// status. The identity pass also supports errors that expose a domain code
// through errors.Is without implementing errors.As.
func normalizeHTTPError(err error) *domain.Error {
	if err == nil {
		return domain.NewError(domain.CodeInternal, "internal server error")
	}

	var de *domain.Error
	if errors.As(err, &de) {
		return de
	}
	if code, ok := codeFromIs(err); ok {
		return domain.NewError(code, err.Error())
	}
	return domain.AsError(err)
}

func codeFromIs(err error) (domain.ErrorCode, bool) {
	candidates := [...]domain.ErrorCode{
		domain.CodeInvalidJSON,
		domain.CodeInvalidCIDR,
		domain.CodeInvalidPrefix,
		domain.CodePrefixOutOfRange,
		domain.CodeInvalidParent,
		domain.CodeNetworkNotFound,
		domain.CodeNetworkOverlap,
		domain.CodeNotContained,
		domain.CodeInvalidState,
		domain.CodeLeafRequired,
		domain.CodeCapacityExceeded,
		domain.CodeInvalidQuery,
		domain.CodeInternal,
	}
	for _, code := range candidates {
		if errors.Is(err, domain.NewError(code, "")) {
			return code, true
		}
	}
	return "", false
}
