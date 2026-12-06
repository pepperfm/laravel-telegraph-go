package telegraph

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-telegram/bot"
)

func TestErrorContractMetadata(t *testing.T) {
	for _, tc := range []struct {
		name         string
		status, code int
		parameters   string
		retry        int
		migrate      int64
		unknown      bool
		cause        error
	}{
		{"bad request", 400, 400, "", 0, 0, false, bot.ErrorBadRequest},
		{"unauthorized", 401, 401, "", 0, 0, false, bot.ErrorUnauthorized},
		{"forbidden", 403, 403, "", 0, 0, false, bot.ErrorForbidden},
		{"not found", 404, 404, "", 0, 0, false, bot.ErrorNotFound},
		{"conflict", 409, 409, "", 0, 0, false, bot.ErrorConflict},
		{"flood", 200, 429, `,"parameters":{"retry_after":17}`, 17, 0, false, bot.ErrorTooManyRequests},
		{"migration", 400, 400, `,"parameters":{"migrate_to_chat_id":-9007199254740993}`, 0, -9007199254740993, false, bot.ErrorBadRequest},
		{"api server error", 200, 500, "", 0, 0, true, nil},
		{"gateway API failure", 502, 400, "", 0, 0, true, bot.ErrorBadRequest},
		{"redirect API failure", 307, 400, "", 0, 0, true, bot.ErrorBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := NewFakeTransport()
			var events []ClientDiagnostic
			c, err := NewClientWithOptions(Bot{ID: 1, Token: "123:fixture"}, ClientOptions{Transport: f, Diagnostics: func(event ClientDiagnostic) { events = append(events, event) }})
			if err != nil {
				t.Fatal(err)
			}
			defer c.CloseIdleConnections()
			body := fmt.Sprintf(`{"ok":false,"error_code":%d,"description":"fixture-private-diagnostic"%s}`, tc.code, tc.parameters)
			if err := f.Reply("sendMessage", tc.status, []byte(body)); err != nil {
				t.Fatal(err)
			}
			msg, err := c.Chat("123").Send(t.Context(), Text("fixture"))
			var d *DeliveryError
			if msg != nil || !errors.As(err, &d) || d.Kind != APIError || d.HTTPStatus != tc.status || d.Code != tc.code || d.RetryAfter != tc.retry || d.MigrateToChatID != tc.migrate || d.Unknown != tc.unknown {
				t.Fatal("typed API metadata lost", err)
			}
			if tc.cause != nil && !errors.Is(err, tc.cause) {
				t.Fatal("API sentinel lost")
			}
			if tc.cause == nil && errors.Unwrap(d) != nil {
				t.Fatal("unexpected underlying error")
			}
			if len(events) != 1 || events[0] != (ClientDiagnostic{HTTPStatus: tc.status, Kind: APIError, APICode: tc.code}) || len(f.Requests()) != 1 {
				t.Fatal("diagnostics or retry mismatch")
			}
			raw, marshalErr := json.Marshal(d)
			if marshalErr != nil {
				t.Fatal(marshalErr)
			}
			for _, out := range []string{string(raw), fmt.Sprintf("%v %+v %#v", err, err, err), fmt.Sprintf("%+v", events)} {
				if strings.Contains(out, "fixture-private-diagnostic") || strings.Contains(out, "123:fixture") {
					t.Fatal("unsafe diagnostic")
				}
			}
		})
	}
	t.Run("success and validation diagnostics", func(t *testing.T) {
		f := NewFakeTransport()
		var events []ClientDiagnostic
		c, err := NewClientWithOptions(Bot{ID: 1, Token: "123:fixture"}, ClientOptions{Transport: f, Diagnostics: func(event ClientDiagnostic) { events = append(events, event) }})
		if err != nil {
			t.Fatal(err)
		}
		defer c.CloseIdleConnections()
		fakeReplyJSON(t, f, "sendMessage", `{"ok":true,"result":{"message_id":42,"chat":{"id":123,"type":"private"},"date":1}}`)
		msg, err := c.Chat("123").Send(t.Context(), Text("fixture"))
		if err != nil || msg == nil || msg.ID != 42 || len(events) != 1 || events[0] != (ClientDiagnostic{HTTPStatus: 200}) {
			t.Fatal("success metadata", err)
		}
		_, err = c.Chat("123").Send(t.Context(), Text(""))
		requireInvalid(t, err)
		if len(events) != 1 || len(f.Requests()) != 1 {
			t.Fatal("validation performed I/O")
		}
	})
}

func TestErrorContractTransportBoundary(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		variant string
		kind    ErrorKind
	}{
		{"nil response", 0, "nil response", ProtocolError},
		{"nil body", 200, "nil body", ProtocolError},
		{"typed nil body", 200, "typed nil", ProtocolError},
		{"invalid status", 0, "body", ProtocolError},
		{"informational final status", 101, "body", ProtocolError},
		{"out of range status", 600, "body", ProtocolError},
		{"response plus error", 200, "both", TransportError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			body := &mediaTestBody{Reader: strings.NewReader(`{"ok":true,"result":{"message_id":42,"chat":{"id":123,"type":"private"},"date":1}}`)}
			var events []ClientDiagnostic
			transport := mediaTestTransport(func(r *http.Request) (*http.Response, error) {
				calls.Add(1)
				if r.Body != nil {
					if err := r.Body.Close(); err != nil {
						return nil, err
					}
				}
				switch tc.variant {
				case "nil response":
					return nil, nil
				case "nil body":
					return &http.Response{StatusCode: tc.status}, nil
				case "typed nil":
					var absent *mediaTestBody
					return &http.Response{StatusCode: tc.status, Body: absent}, nil
				case "both":
					return &http.Response{StatusCode: tc.status, Body: body}, errors.New("fixture-private-diagnostic")
				default:
					return &http.Response{StatusCode: tc.status, Body: body}, nil
				}
			})
			c, err := NewClientWithOptions(Bot{ID: 1, Token: "123:fixture"}, ClientOptions{Transport: transport, Diagnostics: func(event ClientDiagnostic) { events = append(events, event) }})
			if err != nil {
				t.Fatal(err)
			}
			defer c.CloseIdleConnections()
			msg, err := c.Chat("123").Send(t.Context(), Text("fixture"))
			var d *DeliveryError
			if msg != nil || !errors.As(err, &d) || d.Kind != tc.kind || !d.Unknown || calls.Load() != 1 || len(events) != 1 || events[0].Kind != tc.kind {
				t.Fatal("invalid transport outcome", err)
			}
			var want int32
			if tc.variant == "body" || tc.variant == "both" {
				want = 1
			}
			if body.closed.Load() != want || strings.Contains(err.Error(), "fixture-private-diagnostic") {
				t.Fatal("response lifetime or redaction")
			}
		})
	}
}

func TestErrorContractSafeCauses(t *testing.T) {
	raw := errors.New("fixture-private-diagnostic")
	for _, tc := range []struct {
		err  error
		want error
	}{
		{raw, ErrPersistence},
		{fmt.Errorf("private: %w", context.Canceled), context.Canceled},
		{fmt.Errorf("private: %w", context.DeadlineExceeded), context.DeadlineExceeded},
	} {
		if err := safeDBError(tc.err); !errors.Is(err, tc.want) || strings.Contains(err.Error(), "private") {
			t.Fatal("unsafe database cause")
		}
	}
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		err := safeDelivery(fmt.Errorf("private: %w", cause))
		var d *DeliveryError
		if !errors.As(err, &d) || !errors.Is(err, cause) || d.Kind != CanceledError || !d.Unknown || strings.Contains(err.Error(), "private") {
			t.Fatal("cancellation identity lost")
		}
	}
	err := safeDelivery(raw)
	var d *DeliveryError
	if !errors.As(err, &d) || d.Kind != ProtocolError || !d.Unknown || errors.Is(err, raw) {
		t.Fatal("unsafe unknown cause")
	}
	if err := storageFailure(t.Context(), raw); !errors.Is(err, ErrStorage) || errors.Is(err, raw) {
		t.Fatal("unsafe storage cause")
	}

}

func parityErrorContract(t *testing.T) {
	t.Run("typed metadata and diagnostics", TestErrorContractMetadata)
	t.Run("transport boundary", TestErrorContractTransportBoundary)
	t.Run("binary transport boundary", TestErrorContractBinaryTransportBoundary)
	t.Run("safe causes", TestErrorContractSafeCauses)
	t.Run("API and envelope errors", TestDeliveryFailures)
	t.Run("validation before IO", TestMessagingValidation)
	t.Run("cancel during send", TestMessagingCancellation)
	t.Run("deadline during send", TestMessagingDeadline)
	t.Run("transport error", TestMessagingTransportFailure)
	t.Run("invalid administration", TestAdministrationValidation)
	t.Run("invalid interactive", TestInteractiveValidation)
	t.Run("invalid keyboard", TestInvalidKeyboard)
	t.Run("invalid rich content", TestRichReviewInvalidInputTag)
	t.Run("invalid media", TestMediaValidation)
	t.Run("media budget", TestMediaUploadBudget)
	t.Run("download failures", TestDownloadFailures)
	t.Run("invalid webhook updates", TestWebhookInvalidUpdates)
	t.Run("webhook failures", TestWebhookConfigAndFailures)
	t.Run("polling failure", parityPollingAPIErrors)
	t.Run("storage errors", TestStorageReviewValueErrors)
	t.Run("terminal queue cancellation", TestNotificationReviewTerminalFailure)
}

func TestErrorContractBinaryTransportBoundary(t *testing.T) {
	for _, tc := range []struct {
		name, variant string
		kind          ErrorKind
		closed        int32
	}{
		{"nil response", "nil response", ProtocolError, 0},
		{"nil body", "nil body", ProtocolError, 0},
		{"typed nil body", "typed nil", ProtocolError, 0},
		{"invalid status", "status", ProtocolError, 1},
		{"response and error", "both", TransportError, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := NewFakeTransport()
			fakeReplyJSON(t, f, "getFile", fixtureFile)
			body := &mediaTestBody{Reader: strings.NewReader("abcdef")}
			var gets atomic.Int32
			var diagnostics []ClientDiagnostic
			transport := mediaTestTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodPost {
					return f.RoundTrip(r)
				}
				gets.Add(1)
				switch tc.variant {
				case "nil response":
					return nil, nil
				case "nil body":
					return &http.Response{StatusCode: 200}, nil
				case "typed nil":
					var absent *mediaTestBody
					return &http.Response{StatusCode: 200, Body: absent}, nil
				case "status":
					return &http.Response{StatusCode: 600, Body: body}, nil
				default:
					return &http.Response{StatusCode: 200, Body: body}, errors.New("fixture-private-diagnostic")
				}
			})
			c, err := NewClientWithOptions(Bot{ID: 1, Token: "123:fixture"}, ClientOptions{Transport: transport, Diagnostics: func(event ClientDiagnostic) { diagnostics = append(diagnostics, event) }})
			if err != nil {
				t.Fatal(err)
			}
			defer c.CloseIdleConnections()
			var dst bytes.Buffer
			n, err := c.DownloadFile(t.Context(), "file-id", &dst)
			var delivery *DeliveryError
			if n != 0 || dst.Len() != 0 || !errors.As(err, &delivery) || delivery.Kind != tc.kind || delivery.Unknown ||
				gets.Load() != 1 || body.closed.Load() != tc.closed || strings.Contains(err.Error(), "fixture-private-diagnostic") {
				t.Fatal("binary transport boundary", err)
			}
			if len(diagnostics) != 1 || diagnostics[0] != (ClientDiagnostic{HTTPStatus: 200}) {
				t.Fatal("binary response passed through API diagnostics")
			}
		})
	}
}

var errUnexpectedTestDestination = errors.New("unexpected test destination")

// The transport permits connections only to the fixture listener. It never
// uses environment proxies or follows redirects.
func loopbackTransport(address string) *http.Transport {
	dialer := &net.Dialer{Timeout: time.Second}
	return &http.Transport{
		DialContext: func(ctx context.Context, network, requested string) (net.Conn, error) {
			if network != "tcp" || requested != address {
				return nil, errUnexpectedTestDestination
			}
			return dialer.DialContext(ctx, "tcp", address)
		},
	}
}

func newTestBot(t *testing.T, handler http.HandlerFunc) *bot.Bot {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	transport := loopbackTransport(server.Listener.Addr().String())
	t.Cleanup(transport.CloseIdleConnections)
	client := &http.Client{
		Transport: transport,
		Timeout:   2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	b, err := bot.New("123:fixture", bot.WithSkipGetMe(), bot.WithServerURL(server.URL),
		bot.WithHTTPClient(time.Second, client))
	if err != nil {
		t.Fatal("SDK initialization failed")
	}
	return b
}

func TestSDKGetMeContract(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		wantError bool
		wantKind  error
	}{
		{"success", http.StatusOK, `{"ok":true,"result":{"id":123,"is_bot":true,"first_name":"Example","username":"example_bot"}}`, false, nil},
		{"api rejected", http.StatusOK, `{"ok":false,"error_code":400,"description":"bad request"}`, true, bot.ErrorBadRequest},
		{"http rejected", http.StatusForbidden, `{"ok":false,"error_code":403,"description":"forbidden"}`, true, bot.ErrorForbidden},
		{"http gateway error", http.StatusBadGateway, "bad gateway", true, nil},
		{"malformed response", http.StatusOK, "{", true, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newTestBot(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/getMe") {
					t.Error("unexpected SDK request")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				if _, err := io.WriteString(w, tt.body); err != nil {
					t.Error("response write failed")
				}
			})
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			me, err := b.GetMe(ctx)
			if (err != nil) != tt.wantError {
				t.Fatal("unexpected SDK error result")
			}
			if tt.wantKind != nil && !errors.Is(err, tt.wantKind) {
				t.Fatal("unexpected SDK error kind")
			}
			if !tt.wantError && (me == nil || me.ID != 123 || me.Username != "example_bot") {
				t.Fatal("unexpected typed result")
			}
		})
	}
}

func blockingHandler(started chan<- struct{}) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
			w.WriteHeader(http.StatusGatewayTimeout)
		}
	}
}

func TestSDKDeadline(t *testing.T) {
	started := make(chan struct{}, 1)
	b := newTestBot(t, blockingHandler(started))
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	if _, err := b.GetMe(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("SDK did not propagate deadline")
	}
	select {
	case <-started:
	default:
		t.Fatal("deadline expired before the request reached the server")
	}
}

func TestSDKCancellation(t *testing.T) {
	started := make(chan struct{}, 1)
	b := newTestBot(t, blockingHandler(started))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result := make(chan error, 1)
	go func() {
		_, err := b.GetMe(ctx)
		result <- err
	}()

	select {
	case <-started:
		cancel()
	case <-ctx.Done():
		t.Fatal("request did not reach the server")
	}

	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("SDK did not cancel the in-flight request")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("SDK did not return after cancellation")
	}
}

func TestSDKPreCanceledContext(t *testing.T) {
	b := newTestBot(t, func(w http.ResponseWriter, _ *http.Request) {
		t.Error("pre-canceled request reached the server")
		w.WriteHeader(http.StatusBadRequest)
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := b.GetMe(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("SDK did not propagate cancellation")
	}
}

func TestLoopbackTransportRejectsOtherListener(t *testing.T) {
	allowed := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(allowed.Close)
	other := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(other.Close)
	transport := loopbackTransport(allowed.Listener.Addr().String())
	t.Cleanup(transport.CloseIdleConnections)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	conn, err := transport.DialContext(ctx, "tcp", other.Listener.Addr().String())
	if conn != nil {
		if closeErr := conn.Close(); closeErr != nil {
			t.Error("unexpected connection close failed")
		}
		t.Fatal("connection to an unrelated listener established")
	}
	if !errors.Is(err, errUnexpectedTestDestination) {
		t.Fatal("expected explicit test destination rejection")
	}
}
