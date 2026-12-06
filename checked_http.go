package telegraph

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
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

func (h *checkedHTTP) checkResponse(req *http.Request) (*http.Response, error) {
	// A POST must not be replayed by redirect or transport recovery.
	req = req.Clone(req.Context())
	req.GetBody = nil
	resp, err := h.transport.RoundTrip(req)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, canceledDelivery(err, true)
		}
		return nil, &DeliveryError{Kind: TransportError, Unknown: true}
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
