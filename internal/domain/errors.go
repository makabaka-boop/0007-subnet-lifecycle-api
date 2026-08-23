package domain

import "errors"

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
	CodeInternal         ErrorCode = "internal"
)

// Error is a domain error carrying both a stable code and a human message.
type Error struct {
	Code    ErrorCode
	Message string
	cause   error
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Message }

// Unwrap exposes an optional underlying cause for standard error traversal.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// Is compares domain errors by their stable machine-readable code.
func (e *Error) Is(target error) bool {
	other, ok := target.(*Error)
	return ok && e != nil && other != nil && e.Code == other.Code
}

// NewError constructs a *Error.
func NewError(code ErrorCode, msg string) *Error {
	return &Error{Code: code, Message: msg}
}

// WrapError attaches a lower-level cause while keeping the public domain code.
func WrapError(code ErrorCode, msg string, cause error) *Error {
	return &Error{Code: code, Message: msg, cause: cause}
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
	default:
		return 500
	}
}

// AsError extracts a *Error from any error, defaulting to internal.
func AsError(err error) *Error {
	if err == nil {
		return nil
	}
	var de *Error
	if errors.As(err, &de) {
		return de
	}
	return NewError(CodeInternal, err.Error())
}

// IsCode reports whether err or one of its wrapped causes carries code.
func IsCode(err error, code ErrorCode) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, NewError(code, ""))
}
