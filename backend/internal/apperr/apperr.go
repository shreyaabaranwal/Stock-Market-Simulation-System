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

func New(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

func (e *Error) withFields(fields map[string]string) *Error {
	e.Fields = fields
	return e
}

func NotFound(message string) *Error {
	return New(http.StatusNotFound, "NOT_FOUND", message)
}

func StockNotFound() *Error {
	return New(http.StatusNotFound, "STOCK_NOT_FOUND", "This stock is not listed.")
}

func OrderNotFound() *Error {
	return New(http.StatusNotFound, "ORDER_NOT_FOUND", "This order does not exist.")
}

func ClientOrderIDReused() *Error {
	return New(http.StatusConflict, "CLIENT_ORDER_ID_REUSED", "This client order ID was used for a different order.").
		withFields(map[string]string{"client_order_id": "This ID was used for a different order."})
}

func OrderRejected(code, reason, orderID string) *Error {
	return New(http.StatusUnprocessableEntity, code, reason).withFields(map[string]string{"order_id": orderID})
}

func MethodNotAllowed() *Error {
	return New(http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "This method is not supported here.")
}

func NotReady(fields map[string]string) *Error {
	return New(http.StatusServiceUnavailable, "NOT_READY", "A required dependency is unavailable.").withFields(fields)
}

func Internal() *Error {
	return New(http.StatusInternalServerError, "INTERNAL_ERROR", "Something went wrong. Please try again.")
}

func InvalidJSON(fields map[string]string) *Error {
	return New(http.StatusBadRequest, "INVALID_JSON", "The request body is not valid.").withFields(fields)
}

func BodyTooLarge() *Error {
	return New(http.StatusRequestEntityTooLarge, "BODY_TOO_LARGE", "The request body is too large.")
}

func UnsupportedMediaType() *Error {
	return New(http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Send the request body as application/json.")
}

func OriginNotAllowed() *Error {
	return New(http.StatusForbidden, "ORIGIN_NOT_ALLOWED", "Requests from this site are not allowed.")
}

func Validation(fields map[string]string) *Error {
	return New(http.StatusUnprocessableEntity, "VALIDATION_FAILED", "Check the highlighted fields.").withFields(fields)
}

func EmailTaken() *Error {
	return New(http.StatusConflict, "EMAIL_TAKEN", "An account with this email already exists.").
		withFields(map[string]string{"email": "An account with this email already exists."})
}

func InvalidCredentials() *Error {
	return New(http.StatusUnauthorized, "INVALID_CREDENTIALS", "The email or password is incorrect.")
}

func Unauthenticated() *Error {
	return New(http.StatusUnauthorized, "UNAUTHENTICATED", "Log in to continue.")
}

func SessionExpired() *Error {
	return New(http.StatusUnauthorized, "SESSION_EXPIRED", "Your session has ended. Log in again.")
}

func RateLimited() *Error {
	return New(http.StatusTooManyRequests, "RATE_LIMITED", "Too many requests. Wait a moment and try again.")
}
