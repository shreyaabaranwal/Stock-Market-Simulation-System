package apperr

import "net/http"

type Error struct {
	Status  int
	Code    string
	Message string
	Fields  map[string]string
}

func (e *Error) Error() string {
	return e.Code + ": " + e.Message
}

func NotFound(message string) *Error {
	return &Error{Status: http.StatusNotFound, Code: "NOT_FOUND", Message: message}
}

func MethodNotAllowed() *Error {
	return &Error{
		Status:  http.StatusMethodNotAllowed,
		Code:    "METHOD_NOT_ALLOWED",
		Message: "This method is not supported here.",
	}
}

func NotReady(fields map[string]string) *Error {
	return &Error{
		Status:  http.StatusServiceUnavailable,
		Code:    "NOT_READY",
		Message: "A required dependency is unavailable.",
		Fields:  fields,
	}
}

func Internal() *Error {
	return &Error{
		Status:  http.StatusInternalServerError,
		Code:    "INTERNAL_ERROR",
		Message: "Something went wrong. Please try again.",
	}
}
