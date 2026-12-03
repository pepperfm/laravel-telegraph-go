package telegraph

import (
	"context"
	"errors"
	"fmt"

	"github.com/go-telegram/bot"
)

// ErrorKind describes the failure without carrying the upstream error text.
type ErrorKind string

// Delivery error categories.
const (
	ValidationError ErrorKind = "validation"
	TransportError  ErrorKind = "transport"
	HTTPError       ErrorKind = "http"
	APIError        ErrorKind = "api"
	ProtocolError   ErrorKind = "protocol"
	CanceledError   ErrorKind = "canceled"
)

// DeliveryError exposes safe error metadata. Unknown means delivery cannot
// be ruled out; it never authorizes an automatic retry.
type DeliveryError struct {
	Kind            ErrorKind
	HTTPStatus      int
	Code            int
	RetryAfter      int
	MigrateToChatID int64
	Unknown         bool
	cause           error
}

func (e *DeliveryError) Error() string {
	return fmt.Sprintf("telegraph: %s failure (http=%d, code=%d)", e.Kind, e.HTTPStatus, e.Code)
}

// Unwrap returns only a known safe sentinel, never the upstream error.
func (e *DeliveryError) Unwrap() error { return e.cause }

func invalidDelivery() error { return &DeliveryError{Kind: ValidationError, cause: ErrInvalidInput} }

func canceledDelivery(err error, unknown bool) error {
	cause := context.Canceled
	if errors.Is(err, context.DeadlineExceeded) {
		cause = context.DeadlineExceeded
	}
	return &DeliveryError{Kind: CanceledError, Unknown: unknown, cause: cause}
}

func safeDelivery(err error) error {
	if err == nil {
		return nil
	}
	var e *DeliveryError
	if errors.As(err, &e) {
		return e
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return canceledDelivery(err, true)
	}
	return &DeliveryError{Kind: ProtocolError, Unknown: true}
}

func apiCause(code int) error {
	switch code {
	case 400:
		return bot.ErrorBadRequest
	case 401:
		return bot.ErrorUnauthorized
	case 403:
		return bot.ErrorForbidden
	case 404:
		return bot.ErrorNotFound
	case 409:
		return bot.ErrorConflict
	case 429:
		return bot.ErrorTooManyRequests
	default:
		return nil
	}
}
