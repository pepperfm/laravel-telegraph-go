package telegraph

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-telegram/bot"
)

const maxResponseBytes = 2 << 20

type checkedHTTP struct {
	transport      http.RoundTripper
	diagnostics    func(ClientDiagnostic)
	apiTimeout     time.Duration
	pollingTimeout time.Duration
}

type responseEnvelope struct {
	OK         *bool          `json:"ok"`
	Result     jsontext.Value `json:"result"`
	ErrorCode  jsontext.Value `json:"error_code"`
	Parameters jsontext.Value `json:"parameters"`
}

type responseParameters struct {
	RetryAfter      int   `json:"retry_after"`
	MigrateToChatID int64 `json:"migrate_to_chat_id"`
}

// RoundTrip validates status and envelope before the SDK decodes its typed result.
// Keep request serialization and result decoding in the SDK.
func (h *checkedHTTP) RoundTrip(req *http.Request) (*http.Response, error) {
	// Binary downloads share the response-shape guard but must stream with
	// the file client's deadline, not the API envelope reader or diagnostics.
	if req.Method == http.MethodGet {
		return h.checkedTransportResponse(req, false)
	}
	timeout := h.apiTimeout
	if req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/getUpdates") {
		timeout = h.pollingTimeout
	}
	if timeout > 0 {
		ctx, cancel := context.WithTimeout(req.Context(), timeout)
		defer cancel()
		req = req.Clone(ctx)
	}
	resp, err := h.checkResponse(req)
	if h.diagnostics != nil {
		var event ClientDiagnostic
		var delivery *DeliveryError
		if errors.As(err, &delivery) {
			event = ClientDiagnostic{HTTPStatus: delivery.HTTPStatus, Kind: delivery.Kind, APICode: delivery.Code}
		} else if resp != nil {
			event.HTTPStatus = resp.StatusCode
		}
		h.diagnostics(event)
	}
	return resp, err
}

// checkedTransportResponse validates a custom transport's response shape
// before net/http or the JSON reader takes ownership of the body.
func (h *checkedHTTP) checkedTransportResponse(req *http.Request, unknown bool) (*http.Response, error) {
	resp, err := h.transport.RoundTrip(req)
	if err != nil {
		// A broken custom transport may return both a response and an error.
		// The error wins, but the response body remains our responsibility.
		if resp != nil && !nilIO(resp.Body) {
			err = errors.Join(err, resp.Body.Close())
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, canceledDelivery(err, unknown)
		}
		return nil, &DeliveryError{Kind: TransportError, Unknown: unknown}
	}
	// RoundTripper is application-owned. Reject malformed responses instead
	// of dereferencing a nil or typed-nil body before net/http can check it.
	if resp == nil {
		return nil, &DeliveryError{Kind: ProtocolError, Unknown: unknown}
	}
	if nilIO(resp.Body) {
		return nil, &DeliveryError{Kind: ProtocolError, HTTPStatus: resp.StatusCode, Unknown: unknown}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 599 {
		// The status is already malformed; close without reading the body.
		if closeErr := resp.Body.Close(); closeErr != nil {
			if errors.Is(closeErr, context.Canceled) || errors.Is(closeErr, context.DeadlineExceeded) {
				return nil, canceledDelivery(closeErr, unknown)
			}
			return nil, &DeliveryError{Kind: TransportError, HTTPStatus: resp.StatusCode, Unknown: unknown}
		}
		return nil, &DeliveryError{Kind: ProtocolError, HTTPStatus: resp.StatusCode, Unknown: unknown}
	}
	return resp, nil
}

func (h *checkedHTTP) checkResponse(req *http.Request) (*http.Response, error) {
	// A POST must not be replayed by redirect or transport recovery.
	req = req.Clone(req.Context())
	req.GetBody = nil
	resp, err := h.checkedTransportResponse(req, true)
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	closeErr := resp.Body.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, canceledDelivery(err, true)
		}
		return nil, &DeliveryError{Kind: TransportError, HTTPStatus: resp.StatusCode, Unknown: true}
	}
	status := resp.StatusCode
	if len(body) > maxResponseBytes {
		return nil, &DeliveryError{Kind: ProtocolError, HTTPStatus: status, Unknown: true}
	}
	var env responseEnvelope
	// Match case variants as the SDK does, but reject duplicate fields.
	// Keep raw optional fields to distinguish omission from explicit null.
	if err := json.Unmarshal(body, &env, json.MatchCaseInsensitiveNames(true)); err != nil || env.OK == nil {
		// A gateway may return HTML or plain text instead of an API envelope.
		if (status < 200 || status >= 300) && !bytes.HasPrefix(bytes.TrimSpace(body), []byte("{")) {
			return nil, &DeliveryError{Kind: HTTPError, HTTPStatus: status, Unknown: true}
		}
		return nil, &DeliveryError{Kind: ProtocolError, HTTPStatus: status, Unknown: true}
	}
	if !*env.OK {
		var code int
		if len(env.Result) != 0 || json.Unmarshal(env.ErrorCode, &code) != nil || code < 400 || code > 599 {
			return nil, &DeliveryError{Kind: ProtocolError, HTTPStatus: status, Unknown: true}
		}
		var params responseParameters
		if len(env.Parameters) != 0 {
			if env.Parameters.Kind() != '{' || json.Unmarshal(env.Parameters, &params, json.MatchCaseInsensitiveNames(true)) != nil {
				return nil, &DeliveryError{Kind: ProtocolError, HTTPStatus: status, Unknown: true}
			}
		}
		return nil, &DeliveryError{Kind: APIError, HTTPStatus: status, Code: code,
			RetryAfter: max(0, params.RetryAfter), MigrateToChatID: params.MigrateToChatID,
			Unknown: status < 200 || (status >= 300 && status < 400) || status >= 500 || code >= 500, cause: apiCause(code)}
	}
	if len(env.ErrorCode) != 0 || len(env.Parameters) != 0 || len(env.Result) == 0 || env.Result.Kind() == 'n' {
		return nil, &DeliveryError{Kind: ProtocolError, HTTPStatus: status, Unknown: true}
	}
	if status < 200 || status >= 300 {
		return nil, &DeliveryError{Kind: HTTPError, HTTPStatus: status, Unknown: true}
	}
	if req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/getUpdates") && !validPollingBatch(env.Result) {
		return nil, &DeliveryError{Kind: ProtocolError, HTTPStatus: status, Unknown: true}
	}
	if strings.HasSuffix(req.URL.Path, "/getWebhookInfo") && !validWebhookInfoResult(env.Result) {
		return nil, &DeliveryError{Kind: ProtocolError, HTTPStatus: status, Unknown: true}
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}

func (h *checkedHTTP) CloseIdleConnections() {
	if transport, ok := h.transport.(interface{ CloseIdleConnections() }); ok {
		transport.CloseIdleConnections()
	}
}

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
