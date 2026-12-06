package telegraph

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"
)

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
