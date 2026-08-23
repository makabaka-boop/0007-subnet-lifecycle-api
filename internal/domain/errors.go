package domain

// ErrorCode is a stable machine-readable error code returned to API callers.
type ErrorCode string

const (
	CodeInvalidJSON      ErrorCode = "invalid_json"
	CodeInvalidCIDR      ErrorCode = "invalid_cidr"
	CodeInvalidPrefix    ErrorCode = "invalid_prefix"
	CodePrefixOutOfRange ErrorCode = "prefix_out_of_range"
	CodeInvalidParent    ErrorCode = "invalid_parent"
	CodeNetworkNotFound  ErrorCode = "network_not_found"
	CodeNetworkOverlap   ErrorCode = "network_overlap"
	CodeNotContained     ErrorCode = "not_contained"
	CodeInvalidState     ErrorCode = "invalid_state"
	CodeLeafRequired     ErrorCode = "leaf_required"
	CodeCapacityExceeded ErrorCode = "capacity_exceeded"
	CodeInvalidQuery     ErrorCode = "invalid_query"
	CodeRequestCancelled ErrorCode = "request_cancelled"
	CodeInternal         ErrorCode = "internal"
)

// Error is a domain error carrying both a stable code and a human message.
type Error struct {
	Code    ErrorCode
	Message string
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Message }

// NewError constructs a *Error.
func NewError(code ErrorCode, msg string) *Error {
	return &Error{Code: code, Message: msg}
}

// HTTPStatus maps a domain error code to an HTTP status code.
func HTTPStatus(code ErrorCode) int {
	switch code {
	case CodeNetworkNotFound:
		return 404
	case CodeInvalidJSON, CodeInvalidCIDR, CodeInvalidPrefix,
		CodePrefixOutOfRange, CodeInvalidParent, CodeInvalidQuery:
		return 400
	case CodeNetworkOverlap, CodeNotContained, CodeInvalidState,
		CodeLeafRequired, CodeCapacityExceeded:
		return 409
	case CodeRequestCancelled:
		// 499 Client Closed Request: the caller abandoned the in-flight
		// request before the server could report an outcome.
		return 499
	default:
		return 500
	}
}

// AsError extracts a *Error from any error, defaulting to internal.
func AsError(err error) *Error {
	if err == nil {
		return nil
	}
	if de, ok := err.(*Error); ok {
		return de
	}
	return NewError(CodeInternal, err.Error())
}
