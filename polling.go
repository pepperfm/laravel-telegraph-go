package telegraph

import (
	"context"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sync/atomic"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// ErrPollingActive means the same router or client already owns a polling run.
var ErrPollingActive = errors.New("telegraph: polling already active")

// ErrPollingStopped means the SDK exited without a caller cancellation or
// reported terminal error.
var ErrPollingStopped = errors.New("telegraph: polling stopped unexpectedly")

// PollingDispatchError exposes only the safe status of the shared dispatch
// pipeline. Consumer errors and panic values are never included.
type PollingDispatchError struct {
	Status int
}

func (e *PollingDispatchError) Error() string {
	return fmt.Sprintf("telegraph: polling dispatch failed (status=%d)", e.Status)
}

type pollingRun struct {
	router *Webhook
	client *Client
	bot    Bot
	cancel context.CancelCauseFunc
}

type pollingState struct {
	active atomic.Pointer[pollingRun]
}

// StartPolling runs the SDK's native long polling with the same registered
// handlers, bot/chat lookup, policy and middleware as HTTP ingress. The
// caller supplies the Laravel application context and owns cancellation.
// This method blocks until SDK workers and cooperative handlers return.
// It never registers/deletes a webhook or drops pending updates.
func (w *Webhook) StartPolling(ctx context.Context) error {
	if ctx == nil || !w.ready() || w.polling == nil {
		return invalidDelivery()
	}
	if err := ctx.Err(); err != nil {
		return canceledDelivery(err, false)
	}
	if !w.polling.CompareAndSwap(false, true) {
		return ErrPollingActive
	}
	defer w.polling.Store(false)

	// Resolve credentials before the first request. No HTTP secret is used
	// by polling; the router is still bound to its configured database bot.
	startCtx, stop := context.WithTimeout(ctx, w.timeout)
	defer stop()
	_, b, status := w.resolveBot(startCtx)
	if err := startCtx.Err(); err != nil {
		return canceledDelivery(err, false)
	}
	if status != http.StatusOK {
		return &PollingDispatchError{Status: status}
	}
	client, err := w.newClient(b, w.timeout)
	if client != nil {
		defer client.CloseIdleConnections()
	}
	if contextErr := startCtx.Err(); contextErr != nil {
		return canceledDelivery(contextErr, false)
	}
	if err != nil || client == nil || client.polling == nil || client.botID != b.ID {
		return invalidDelivery()
	}
	stop()

	runCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	run := &pollingRun{router: w, client: client, bot: b, cancel: cancel}
	if !client.polling.active.CompareAndSwap(nil, run) {
		return ErrPollingActive
	}
	defer client.polling.active.Store(nil)
	client.sdk.Start(runCtx)
	if cause := context.Cause(runCtx); cause != nil {
		if ctx.Err() != nil {
			return canceledDelivery(ctx.Err(), false)
		}
		return cause
	}
	return ErrPollingStopped
}

func (s *pollingState) handle(ctx context.Context, _ *bot.Bot, update *models.Update) {
	run := s.active.Load()
	if run == nil || ctx.Err() != nil {
		return
	}
	defer func() {
		if recover() != nil {
			run.cancel(&PollingDispatchError{Status: http.StatusInternalServerError})
		}
	}()
	if update == nil || update.ID <= 0 {
		run.cancel(badResult())
		return
	}
	if emptyPollingUpdate(update) {
		update = nil
	}
	eventCtx, cancel := context.WithTimeout(ctx, run.router.timeout)
	defer cancel()
	status := run.router.dispatchUpdate(eventCtx, update, run.router.typed.snapshot(), run)
	if status != http.StatusOK && ctx.Err() == nil {
		run.cancel(&PollingDispatchError{Status: status})
	}
}

func (s *pollingState) report(err error) {
	run := s.active.Load()
	if run == nil {
		return
	}
	var delivery *DeliveryError
	if errors.As(err, &delivery) {
		// Native SDK backoff handles transient read failures. Stop on 4xx
		// (including rate limits; caller may honor RetryAfter), or invalid
		// envelopes/updates. Never retry a handler's delivery operation.
		if delivery.Kind == TransportError || delivery.Kind == CanceledError ||
			(delivery.Kind == HTTPError && delivery.HTTPStatus >= 500) ||
			(delivery.Kind == APIError && delivery.Code >= 500) {
			return
		}
		run.cancel(delivery)
		return
	}
	// The SDK may include raw update JSON in decoding errors. Do not retain it.
	run.cancel(badResult())
}

// Validate the bounded batch before the SDK advances its native offset.
// Reuse the webhook's essential wire checks; the SDK still owns decoding
// and dispatch, and no parallel offset counter or queue is maintained.
func validPollingBatch(raw jsontext.Value) bool {
	var updates []jsontext.Value
	if raw.Kind() != '[' || json.Unmarshal(raw, &updates) != nil {
		return false
	}
	for _, value := range updates {
		if len(value) > MaxWebhookBodyBytes {
			return false
		}
		var head struct {
			ID int64 `json:"update_id"`
		}
		if json.Unmarshal(value, &head) != nil || head.ID <= 0 || head.ID == 1<<63-1 {
			return false
		}
		update, err := decodeWebhookUpdate(value, true)
		if err != nil {
			return false
		}
		// The pinned SDK uses encoding/json, whose case matching differs
		// from the strict webhook decoder. Validate the actual DTO it will
		// dispatch, not just another interpretation of the same bytes.
		var native models.Update
		if stdjson.Unmarshal(value, &native) != nil || native.ID != head.ID {
			return false
		}
		if update == nil {
			if !emptyPollingUpdate(&native) {
				return false
			}
			continue
		}
		if !reflect.DeepEqual(update, &native) {
			return false
		}
		event := UpdateContext{Update: update}
		setTypedContext(&event)
		if !validTypedContext(&event) {
			return false
		}
	}
	return true
}

// A future discriminator unknown to both decoders yields an ID-only DTO.
// Let the SDK settle its offset, but never invoke a typed fallback for it.
func emptyPollingUpdate(update *models.Update) bool {
	return *update == (models.Update{ID: update.ID})
}
