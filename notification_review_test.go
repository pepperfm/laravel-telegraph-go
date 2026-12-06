package telegraph

import (
	"context"
	"encoding/json/v2"
	"errors"
	"testing"

	"github.com/go-telegram/bot/models"
	"go.laravel.com/queue"
)

func TestNotificationReviewMarkup(t *testing.T) {
	route := NotificationRoute{BotID: 1, ChatID: "123"}
	for _, tc := range []struct {
		name, raw string
	}{
		{"force reply", `{"text":"x","keyboard":{"inline_keyboard":[],"force_reply":true}}`},
		{"null rows", `{"text":"x","keyboard":{"inline_keyboard":null}}`},
		{"missing rows", `{"text":"x","keyboard":{}}`},
		{"empty row", `{"text":"x","keyboard":{"inline_keyboard":[[]]}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var n NotificationMessage
			if err := json.Unmarshal([]byte(tc.raw), &n); err != nil {
				t.Fatal(err)
			}
			if !errors.Is(n.Validate(), ErrInvalidInput) {
				t.Error("invalid notification markup accepted")
			}
			if _, err := NewQueuedRequest(route, n, nil); !errors.Is(err, ErrInvalidInput) {
				t.Error("invalid queued markup accepted")
			}
			if _, err := NewQueuedRequest(route, n, &QueuedAttachment{Kind: QueuedPhoto, FileID: "fixture_id"}); !errors.Is(err, ErrInvalidInput) {
				t.Error("invalid media markup accepted")
			}
		})
	}
	for _, markup := range []*models.InlineKeyboardMarkup{nil, {InlineKeyboard: [][]models.InlineKeyboardButton{}}} {
		n := NotificationMessage{Text: "x", Keyboard: markup}
		job, err := NewQueuedRequest(route, n, nil)
		if err != nil || (job.Message.Keyboard == nil) != (markup == nil) {
			t.Fatal("valid absent/empty keyboard lost", err)
		}
		if markup != nil && job.Message.Keyboard.InlineKeyboard == nil {
			t.Fatal("explicit empty keyboard normalized to null")
		}
	}
}

type cancellationReviewKey struct{}
type cancellationReviewJob struct {
	CancelAfter bool
}

func (cancellationReviewJob) JobName() string           { return "fixture.cancel-review" }
func (cancellationReviewJob) JobOptions() queue.Options { return queue.Options{Tries: 3} }
func (j cancellationReviewJob) Handle(ctx context.Context) error {
	cancel, ok := ctx.Value(cancellationReviewKey{}).(context.CancelFunc)
	if !ok {
		return errors.New("fixture cancellation hook missing")
	}
	if !j.CancelAfter {
		cancel()
	}
	err := terminalQueueFailure(ctx, canceledDelivery(context.Canceled, true))
	if j.CancelAfter {
		cancel()
	}
	return err
}

func TestNotificationReviewTerminalFailure(t *testing.T) {
	q, err := queue.New(queue.Config{
		Default:     "sync",
		Connections: map[string]queue.Connection{"sync": {Driver: queue.SyncDriver}},
		Jobs:        []any{cancellationReviewJob{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := q.Close(); err != nil {
			t.Error(err)
		}
	}()
	for _, tc := range []struct {
		name  string
		after bool
	}{{"already canceled", false}, {"canceled after handler wraps error", true}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			ctx = context.WithValue(ctx, cancellationReviewKey{}, cancel)
			res := q.Attempt(ctx, cancellationReviewJob{CancelAfter: tc.after}, 1, "")
			var delivery *DeliveryError
			if res.Outcome != queue.Failed || res.Retryable ||
				!errors.As(res.Err, &delivery) || delivery.Kind != CanceledError || !delivery.Unknown {
				t.Fatal("terminal cancellation metadata lost")
			}
		})
	}
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		err := terminalQueueFailure(t.Context(), canceledDelivery(cause, true))
		var delivery *DeliveryError
		if !errors.Is(err, cause) || !errors.As(err, &delivery) || !delivery.Unknown {
			t.Fatal("ordinary synchronous error identity lost")
		}
	}
}
