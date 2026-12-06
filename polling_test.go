package telegraph

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func pollingFixture(t *testing.T, cfg WebhookConfig, options ClientOptions, handlers ...Registration) (*Webhook, *webhookFixtureStore) {
	t.Helper()
	w, store := webhookFixture(t, cfg, handlers...)
	if options.Transport == nil {
		t.Fatal("polling test requires an isolated transport")
	}
	w.newClient = func(b Bot, _ time.Duration) (*Client, error) {
		return NewClientWithOptions(b, options)
	}
	return w, store
}

func pollForm(t *testing.T, r *http.Request) bool {
	t.Helper()
	if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/getUpdates") {
		t.Error("unexpected polling API call")
		return false
	}
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		t.Error("invalid polling form")
		return false
	}
	if err := r.MultipartForm.RemoveAll(); err != nil {
		t.Error("poll form cleanup")
		return false
	}
	return true
}

func pollResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: webhookTestBody(body)}
}

func pollBatch(updates ...string) *http.Response {
	return pollResponse(200, `{"ok":true,"result":[`+strings.Join(updates, ",")+`]}`)
}

func awaitPoll[T any](t *testing.T, ctx context.Context, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-ctx.Done():
		t.Fatal("polling synchronization deadline")
		var zero T
		return zero
	}
}

func parityPollingLifecycle(t *testing.T) {
	t.Run("native wire routing and restart", parityPollingWire)
	t.Run("cancel with pending work", parityPollingPending)
	t.Run("terminal API errors", parityPollingAPIErrors)
	t.Run("transient failures", parityPollingTransient)
	t.Run("dispatch failures", parityPollingDispatchFailures)
	t.Run("malformed batch", parityPollingMalformed)
	t.Run("startup validation", parityPollingStartup)
	t.Run("unexpected worker exit", parityPollingWorkerExit)
}

func parityPollingWire(t *testing.T) {
	const inline = `{"update_id":124,"inline_query":{"id":"fixture","from":{"id":123,"is_bot":false,"first_name":"Example"},"query":"","offset":""}}`
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	var requests atomic.Int32
	offsets := make(chan string, 4)
	events := make(chan string, 4)
	var eventClient *Client
	cfg := WebhookConfig{Policy: func(_ context.Context, e UpdateContext) error {
		events <- "policy"
		if e.Bot.ID != 1 || e.Client == nil {
			t.Error("wrong bound bot")
		}
		return nil
	}}
	w, store := pollingFixture(t, cfg, ClientOptions{
		LastUpdateID: 100, PollTimeout: 3 * time.Second,
		AllowedUpdates: bot.AllowedUpdates{models.AllowedUpdateMessage, models.AllowedUpdateInlineQuery},
		Transport: mediaTestTransport(func(r *http.Request) (*http.Response, error) {
			if !pollForm(t, r) {
				return nil, errors.New("bad request")
			}
			if r.FormValue("timeout") != "2" || r.FormValue("allowed_updates") != `["message","inline_query"]` {
				t.Error("poll configuration lost")
			}
			offsets <- r.FormValue("offset")
			if requests.Add(1) == 1 {
				return pollBatch(startUpdate, inline), nil
			}
			<-r.Context().Done()
			return nil, r.Context().Err()
		}),
	}, Command("start", func(_ context.Context, e UpdateContext) error {
		eventClient = e.Client
		if e.Command != "start" || e.Parameter != "abc" || e.Chat == nil || e.Chat.ID != 123 {
			t.Error("legacy command context lost")
		}
		events <- "command"
		return nil
	}))
	if err := w.RegisterUpdate("inline", func(u *models.Update) bool { return u.InlineQuery != nil }, func(_ context.Context, e UpdateContext) error {
		if e.Client != eventClient || e.Chat != nil || e.From == nil {
			t.Error("client reuse or typed context mismatch")
		}
		events <- "inline"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 0 || store.opens.Load() != 0 {
		t.Fatal("construction made requests")
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- w.StartPolling(runCtx) }()
	if got := awaitPoll(t, ctx, offsets); got != "101" {
		t.Fatal("initial offset mismatch", got)
	}
	got := make([]string, 4)
	for i := range got {
		got[i] = awaitPoll(t, ctx, events)
	}
	if !slices.Equal(got, []string{"policy", "command", "policy", "inline"}) {
		t.Fatal("dispatch order", got)
	}
	if got := awaitPoll(t, ctx, offsets); got != "125" {
		t.Fatal("next offset mismatch", got)
	}
	if !errors.Is(w.StartPolling(ctx), ErrPollingActive) {
		t.Fatal("duplicate start accepted")
	}
	cancel()
	if !errors.Is(awaitPoll(t, ctx, done), context.Canceled) {
		t.Fatal("cancellation lost")
	}
	if store.writes.Load() != 0 {
		t.Fatal("implicit chat writes")
	}
	runCtx2, cancel2 := context.WithCancel(ctx)
	defer cancel2()
	go func() { done <- w.StartPolling(runCtx2) }()
	if got := awaitPoll(t, ctx, offsets); got != "101" {
		t.Fatal("new run did not use configured checkpoint", got)
	}
	cancel2()
	if !errors.Is(awaitPoll(t, ctx, done), context.Canceled) {
		t.Fatal("restart failed")
	}
}

func parityPollingPending(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	entered, released := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	w, _ := pollingFixture(t, WebhookConfig{}, ClientOptions{
		Transport: mediaTestTransport(func(r *http.Request) (*http.Response, error) {
			if !pollForm(t, r) {
				return nil, errors.New("bad request")
			}
			return pollBatch(startUpdate, strings.Replace(startUpdate, `"update_id":123`, `"update_id":124`, 1)), nil
		}),
	}, Command("start", func(ctx context.Context, _ UpdateContext) error {
		if calls.Add(1) == 1 {
			close(entered)
			<-ctx.Done()
			close(released)
		}
		return ctx.Err()
	}))
	done := make(chan error, 1)
	go func() { done <- w.StartPolling(runCtx) }()
	awaitPoll(t, ctx, entered)
	cancel()
	awaitPoll(t, ctx, released)
	if !errors.Is(awaitPoll(t, ctx, done), context.Canceled) || calls.Load() != 1 {
		t.Fatal("pending update dispatched on cancellation")
	}
}

func parityPollingAPIErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		cause  error
	}{{401, bot.ErrorUnauthorized}, {409, bot.ErrorConflict}, {429, bot.ErrorTooManyRequests}} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
			defer stop()
			var calls atomic.Int32
			w, _ := pollingFixture(t, WebhookConfig{}, ClientOptions{
				Transport: mediaTestTransport(func(r *http.Request) (*http.Response, error) {
					calls.Add(1)
					if !pollForm(t, r) {
						return nil, errors.New("bad request")
					}
					return pollResponse(tc.status, fmt.Sprintf(`{"ok":false,"error_code":%d,"description":"private fixture","parameters":{"retry_after":3}}`, tc.status)), nil
				}),
			})
			err := w.StartPolling(ctx)
			var delivery *DeliveryError
			if !errors.As(err, &delivery) || !errors.Is(err, tc.cause) || delivery.Code != tc.status || calls.Load() != 1 || strings.Contains(err.Error(), "private fixture") {
				t.Fatalf("terminal API error not preserved: %v, calls=%d", err, calls.Load())
			}
			if tc.status == 429 && delivery.RetryAfter != 3 {
				t.Fatal("retry_after lost")
			}
		})
	}
}

func parityPollingTransient(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var calls atomic.Int32
	diagnostics := make(chan ClientDiagnostic, 4)
	w, _ := pollingFixture(t, WebhookConfig{}, ClientOptions{
		Diagnostics: func(event ClientDiagnostic) { diagnostics <- event },
		Transport: mediaTestTransport(func(r *http.Request) (*http.Response, error) {
			if !pollForm(t, r) {
				return nil, errors.New("bad request")
			}
			switch calls.Add(1) {
			case 1, 2:
				return nil, errors.New("private transport fixture")
			case 3:
				return pollResponse(503, `{"ok":false,"error_code":503,"description":"temporary"}`), nil
			default:
				<-r.Context().Done()
				return nil, r.Context().Err()
			}
		}),
	})
	done := make(chan error, 1)
	go func() { done <- w.StartPolling(runCtx) }()
	for _, kind := range []ErrorKind{TransportError, TransportError, APIError} {
		if event := awaitPoll(t, ctx, diagnostics); event.Kind != kind {
			t.Fatal("diagnostics lost", event)
		}
	}
	cancel()
	if !errors.Is(awaitPoll(t, ctx, done), context.Canceled) || calls.Load() != 3 {
		t.Fatal("cancel during SDK backoff failed")
	}
}

func parityPollingDispatchFailures(t *testing.T) {
	for _, tc := range []struct {
		name            string
		policy, handler UpdateHandler
		status          int
	}{
		{"handler error", nil, func(context.Context, UpdateContext) error { return errors.New("private fixture") }, 500},
		{"handler panic", nil, func(context.Context, UpdateContext) error { panic("private fixture") }, 500},
		{"policy rejection", func(context.Context, UpdateContext) error { return ErrWebhookRejected }, nil, 403},
		{"handler deadline", nil, func(ctx context.Context, _ UpdateContext) error { <-ctx.Done(); return ctx.Err() }, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
			defer stop()
			var handled, requests atomic.Int32
			w, _ := pollingFixture(t, WebhookConfig{Policy: tc.policy, Timeout: 100 * time.Millisecond}, ClientOptions{
				Transport: mediaTestTransport(func(r *http.Request) (*http.Response, error) {
					if !pollForm(t, r) {
						return nil, errors.New("bad request")
					}
					if requests.Add(1) == 1 {
						return pollBatch(startUpdate), nil
					}
					<-r.Context().Done()
					return nil, r.Context().Err()
				}),
			}, Command("start", func(ctx context.Context, e UpdateContext) error {
				handled.Add(1)
				if tc.handler != nil {
					return tc.handler(ctx, e)
				}
				return nil
			}))
			err := w.StartPolling(ctx)
			var dispatch *PollingDispatchError
			if !errors.As(err, &dispatch) || dispatch.Status != tc.status || strings.Contains(err.Error(), "private fixture") {
				t.Fatalf("unsafe or unexpected dispatch result: %v", err)
			}
			want := int32(1)
			if tc.policy != nil {
				want = 0
			}
			if handled.Load() != want {
				t.Fatal("handler call count", handled.Load())
			}
		})
	}
}

func parityPollingMalformed(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"not an array", `{"ok":true,"result":{}}`},
		{"invalid ID", `{"ok":true,"result":[{"update_id":0,"message":{}}]}`},
		{"overflow ID", `{"ok":true,"result":[{"update_id":9223372036854775807,"future":{}}]}`},
		{"invalid known update", `{"ok":true,"result":[{"update_id":123,"message":{}}]}`},
		{"mixed valid invalid", `{"ok":true,"result":[` + startUpdate + `,{"update_id":124,"poll":{"id":"fixture"}}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
			defer stop()
			var handled, requests atomic.Int32
			w, _ := pollingFixture(t, WebhookConfig{}, ClientOptions{
				Transport: mediaTestTransport(func(r *http.Request) (*http.Response, error) {
					if !pollForm(t, r) {
						return nil, errors.New("bad request")
					}
					requests.Add(1)
					return pollResponse(200, tc.body), nil
				}),
			}, Command("start", func(context.Context, UpdateContext) error { handled.Add(1); return nil }))
			err := w.StartPolling(ctx)
			var delivery *DeliveryError
			if !errors.As(err, &delivery) || delivery.Kind != ProtocolError || requests.Load() != 1 || handled.Load() != 0 {
				t.Fatalf("malformed batch not rejected: %v calls=%d handled=%d", err, requests.Load(), handled.Load())
			}
		})
	}
}

func parityPollingStartup(t *testing.T) {
	w, store := pollingFixture(t, WebhookConfig{}, ClientOptions{
		Transport: mediaTestTransport(func(*http.Request) (*http.Response, error) {
			t.Error("startup validation issued a request")
			return nil, errors.New("unexpected request")
		}),
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(w.StartPolling(ctx), context.Canceled) || store.opens.Load() != 0 {
		t.Fatal("pre-canceled startup accessed store")
	}
	store.bot.ID = 2
	var dispatch *PollingDispatchError
	if err := w.StartPolling(t.Context()); !errors.As(err, &dispatch) || dispatch.Status != 403 {
		t.Fatalf("missing bot accepted: %v", err)
	}
	if err := ((*Webhook)(nil)).StartPolling(t.Context()); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("nil router accepted")
	}
}

func parityPollingWorkerExit(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
	defer stop()
	var requests atomic.Int32
	w, _ := pollingFixture(t, WebhookConfig{}, ClientOptions{
		Transport: mediaTestTransport(func(r *http.Request) (*http.Response, error) {
			if !pollForm(t, r) {
				return nil, errors.New("bad request")
			}
			if requests.Add(1) == 1 {
				return pollBatch(startUpdate), nil
			}
			<-r.Context().Done()
			return nil, r.Context().Err()
		}),
	}, Command("start", func(context.Context, UpdateContext) error { runtime.Goexit(); return nil }))
	if err := w.StartPolling(ctx); !errors.Is(err, ErrPollingStopped) {
		t.Fatalf("unexpected worker exit not reported: %v", err)
	}
}

func TestPollingReviewDecoderAgreement(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		reject     bool
	}{
		{"unknown update", `{"update_id":123,"future_update":{}}`, false},
		{"noncanonical discriminator", strings.Replace(startUpdate, `"message":`, `"MESSAGE":`, 1), true},
		{"missing sender flag bypass", strings.Replace(strings.Replace(startUpdate, `"message":`, `"MESSAGE":`, 1), `"is_bot":false,`, "", 1), true},
		{"conflicting nested actor flag", `{"update_id":123,"inline_query":{"id":"fixture","from":{"id":123,"first_name":"Example","is_bot":false,"IS_BOT":true},"query":"","offset":""}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
			defer stop()
			runCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			var requests, calls atomic.Int32
			handler := func(context.Context, UpdateContext) error {
				calls.Add(1)
				cancel()
				return nil
			}
			w, store := pollingFixture(t, WebhookConfig{Policy: handler}, ClientOptions{
				Transport: mediaTestTransport(func(r *http.Request) (*http.Response, error) {
					if !pollForm(t, r) {
						return nil, errors.New("bad poll form")
					}
					if requests.Add(1) == 1 {
						return pollBatch(tc.body), nil
					}
					if r.FormValue("offset") != "124" {
						t.Error("unknown update offset not advanced")
					}
					cancel()
					return nil, context.Canceled
				}),
			}, Command("start", handler))
			if err := w.RegisterUpdate("fallback", func(*models.Update) bool { calls.Add(1); return true }, handler); err != nil {
				t.Fatal(err)
			}
			err := w.StartPolling(runCtx)
			if tc.reject {
				var delivery *DeliveryError
				if !errors.As(err, &delivery) || delivery.Kind != ProtocolError || requests.Load() != 1 {
					t.Errorf("expected terminal protocol error; got %v, requests=%d", err, requests.Load())
				}
			} else if !errors.Is(err, context.Canceled) || requests.Load() != 2 {
				t.Errorf("unknown update did not settle as no-op: %v", err)
			}
			if calls.Load() != 0 || store.chatReads.Load() != 0 || store.writes.Load() != 0 {
				t.Errorf("unvalidated update reached dispatch: calls=%d", calls.Load())
			}
		})
	}
}

func TestPollingReviewStartupCancellation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		deadline bool
	}{
		{"cancel during lookup", false}, {"deadline during lookup", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			cfg := WebhookConfig{}
			if tc.deadline {
				cfg.Timeout = 20 * time.Millisecond
			}
			var requests atomic.Int32
			w, _ := pollingFixture(t, cfg, ClientOptions{
				Transport: mediaTestTransport(func(*http.Request) (*http.Response, error) {
					requests.Add(1)
					return nil, errors.New("unexpected request")
				}),
			})
			w.openStore = func(startCtx context.Context) (webhookStore, error) {
				if !tc.deadline {
					cancel()
				}
				<-startCtx.Done()
				return nil, startCtx.Err()
			}
			want := context.Canceled
			if tc.deadline {
				want = context.DeadlineExceeded
			}
			if err := w.StartPolling(ctx); !errors.Is(err, want) || requests.Load() != 0 {
				t.Fatalf("startup context error lost: %v", err)
			}
		})
	}
}

func TestPollingReviewValidCallbacks(t *testing.T) {
	for _, tc := range []struct {
		name, body string
	}{
		{"accessible", callbackUpdate},
		{"inaccessible", strings.Replace(callbackUpdate, `"date":1`, `"date":0`, 1)},
		{"inline", `{"update_id":124,"callback_query":{"id":"query-id","from":{"id":123,"is_bot":false,"first_name":"Example"},"chat_instance":"instance","data":"action:open;id:123","inline_message_id":"fixture"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !validPollingBatch([]byte("[" + tc.body + "]")) {
				t.Fatal("valid callback rejected")
			}
		})
	}
}
