package httpproblem

import "net/http"

// New returns a problem with the given HTTP status code and detail.
//
// Type is left empty, so it serialises as about:blank; Title is set to
// http.StatusText(status), which is the empty string for a status code the
// standard library does not know. Extensions is nil.
//
// New never returns nil, and never validates status: an out-of-range code is
// stored as given and only surfaces in [Problem.Validate], [Problem.Normalize]
// and [Write].
func New(status int, detail string) *Problem {
	return &Problem{
		Title:  http.StatusText(status),
		Status: status,
		Detail: detail,
	}
}

// The constructors below are New with the status code fixed. Their names track
// the net/http status constants, not the newer RFC 9110 phrasing, so that the
// title each one produces is never a surprise.

// BadRequest returns a 400 problem.
func BadRequest(detail string) *Problem { return New(http.StatusBadRequest, detail) }

// Unauthorized returns a 401 problem.
func Unauthorized(detail string) *Problem { return New(http.StatusUnauthorized, detail) }

// PaymentRequired returns a 402 problem.
func PaymentRequired(detail string) *Problem { return New(http.StatusPaymentRequired, detail) }

// Forbidden returns a 403 problem.
func Forbidden(detail string) *Problem { return New(http.StatusForbidden, detail) }

// NotFound returns a 404 problem.
func NotFound(detail string) *Problem { return New(http.StatusNotFound, detail) }

// MethodNotAllowed returns a 405 problem.
func MethodNotAllowed(detail string) *Problem { return New(http.StatusMethodNotAllowed, detail) }

// NotAcceptable returns a 406 problem.
func NotAcceptable(detail string) *Problem { return New(http.StatusNotAcceptable, detail) }

// RequestTimeout returns a 408 problem.
func RequestTimeout(detail string) *Problem { return New(http.StatusRequestTimeout, detail) }

// Conflict returns a 409 problem.
func Conflict(detail string) *Problem { return New(http.StatusConflict, detail) }

// Gone returns a 410 problem.
func Gone(detail string) *Problem { return New(http.StatusGone, detail) }

// PreconditionFailed returns a 412 problem.
func PreconditionFailed(detail string) *Problem { return New(http.StatusPreconditionFailed, detail) }

// RequestEntityTooLarge returns a 413 problem.
func RequestEntityTooLarge(detail string) *Problem {
	return New(http.StatusRequestEntityTooLarge, detail)
}

// UnsupportedMediaType returns a 415 problem.
func UnsupportedMediaType(detail string) *Problem {
	return New(http.StatusUnsupportedMediaType, detail)
}

// UnprocessableEntity returns a 422 problem.
func UnprocessableEntity(detail string) *Problem { return New(http.StatusUnprocessableEntity, detail) }

// TooManyRequests returns a 429 problem.
func TooManyRequests(detail string) *Problem { return New(http.StatusTooManyRequests, detail) }

// InternalServerError returns a 500 problem.
func InternalServerError(detail string) *Problem {
	return New(http.StatusInternalServerError, detail)
}

// NotImplemented returns a 501 problem.
func NotImplemented(detail string) *Problem { return New(http.StatusNotImplemented, detail) }

// BadGateway returns a 502 problem.
func BadGateway(detail string) *Problem { return New(http.StatusBadGateway, detail) }

// ServiceUnavailable returns a 503 problem.
func ServiceUnavailable(detail string) *Problem { return New(http.StatusServiceUnavailable, detail) }

// GatewayTimeout returns a 504 problem.
func GatewayTimeout(detail string) *Problem { return New(http.StatusGatewayTimeout, detail) }
