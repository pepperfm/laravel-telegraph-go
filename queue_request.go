package telegraph

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"go.laravel.com/queue"
	"go.laravel.com/storage"
)

// QueueRequestVersion identifies the serializable standalone job format.
const QueueRequestVersion = 1

// QueueOptions configures an explicitly installed job handler. These handles
// are application-owned, never serialized into a job.
type QueueOptions struct {
	Transport http.RoundTripper
	Files     *storage.Disk
}

// NewWithQueue registers the regular package plus its standalone request job.
// A nil transport uses the default SDK transport. Files optionally supplies a
// trusted private disk resolved by the application, not by the job payload.
func NewWithQueue(options QueueOptions) *Telegraph {
	return &Telegraph{queue: &options}
}

// ErrQueueDispatch identifies a native queue failure. It does not prove that
// a job was not accepted or executed.
var ErrQueueDispatch = errors.New("telegraph: queue dispatch failed")

// QueuedRequest is a standalone typed delivery, distinct from Laravel's own
// notification jobs. It contains neither an endpoint nor bot credentials.
type QueuedRequest struct {
	Version    int                 `json:"version"`
	Route      NotificationRoute   `json:"route"`
	Message    NotificationMessage `json:"message"`
	Attachment *QueuedAttachment   `json:"attachment,omitzero"`
}

// NewQueuedRequest snapshots and validates a text or single-media request.
// For media, Message.Text is the optional caption; use nil attachment for text.
func NewQueuedRequest(route NotificationRoute, message NotificationMessage, attachment *QueuedAttachment) (QueuedRequest, error) {
	j := QueuedRequest{Version: QueueRequestVersion, Route: route, Message: message}
	if attachment != nil {
		file := *attachment
		j.Attachment = &file
	}
	if err := j.Validate(); err != nil {
		return QueuedRequest{}, err
	}
	// The native keyboard consists of independently owned rows/buttons.
	if message.Keyboard != nil {
		m, err := message.buildMessage(attachment != nil)
		if err != nil {
			return QueuedRequest{}, err
		}
		j.Message.Keyboard, err = m.keyboard.Markup()
		if err != nil {
			return QueuedRequest{}, err
		}
	}
	return j, nil
}

// JobName is stable while jobs of this version are pending.
func (QueuedRequest) JobName() string { return "telegraph.send-request" }

// JobOptions prohibits automatic retry, including ambiguous delivery.
func (QueuedRequest) JobOptions() queue.Options { return queue.Options{Tries: 1} }

// Validate checks the supported typed request without contacting a backend.
func (j QueuedRequest) Validate() error {
	if j.Version != QueueRequestVersion || j.Route.BotID <= 0 || !validNumericChatID(j.Route.ChatID) ||
		j.Message.BotID != 0 || j.Message.ChatID != "" {
		return invalidDelivery()
	}
	if _, err := j.Message.buildMessage(j.Attachment != nil); err != nil {
		return err
	}
	if j.Attachment != nil {
		return j.Attachment.validate(j.Message)
	}
	return nil
}

// Dispatch submits the validated request to the application's native queue.
// The caller owns worker startup and queue/connection configuration.
func (j QueuedRequest) Dispatch(ctx context.Context) (queue.JobID, error) {
	if ctx == nil {
		return "", invalidDelivery()
	}
	if err := ctx.Err(); err != nil {
		return "", canceledDelivery(err, false)
	}
	if err := j.Validate(); err != nil {
		return "", err
	}
	id, err := queue.Dispatch(ctx, j)
	if err != nil {
		// Native sync connections may execute the job during Dispatch.
		// Preserve delivery identity, especially an unknown outcome.
		var delivery *DeliveryError
		if errors.As(err, &delivery) {
			return id, delivery
		}
		for _, known := range []error{sql.ErrNoRows, ErrInvalidInput, ErrSchema, ErrStorage, ErrStorageValue, context.Canceled, context.DeadlineExceeded} {
			if errors.Is(err, known) {
				return id, known
			}
		}
		return id, ErrQueueDispatch
	}
	return id, nil
}

// Handle runs one registered job using the current persisted bot and chat.
// Every failure is terminal; manual replay after unknown outcomes is unsafe.
func (j QueuedRequest) Handle(ctx context.Context) error {
	if err := j.Validate(); err != nil {
		return queue.Fail(err)
	}
	if ctx == nil {
		return queue.Fail(invalidDelivery())
	}
	if err := ctx.Err(); err != nil {
		return terminalQueueFailure(ctx, canceledDelivery(err, false))
	}
	p := From(ctx)
	if p == nil || p.queue == nil {
		return queue.Fail(invalidDelivery())
	}
	var err error
	if j.Attachment == nil {
		err = deliverNotification(ctx, j.Route, j.Message, p.queue.Transport)
	} else {
		err = deliverToStoredChat(ctx, j.Route, p.queue.Transport, func(ctx context.Context, target ChatClient) error {
			return j.Attachment.send(ctx, target, j.Message, p.queue.Files)
		})
	}
	if err != nil {
		return terminalQueueFailure(ctx, err)
	}
	return nil
}
