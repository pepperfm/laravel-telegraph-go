package telegraph

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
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

// QueuedMediaKind limits queued attachments to supported native send methods.
type QueuedMediaKind string

const (
	// QueuedPhoto sends a photo.
	QueuedPhoto QueuedMediaKind = "photo"
	// QueuedDocument sends a document.
	QueuedDocument QueuedMediaKind = "document"
	// QueuedVideo sends a video.
	QueuedVideo QueuedMediaKind = "video"
	// QueuedAnimation sends a animation.
	QueuedAnimation QueuedMediaKind = "animation"
	// QueuedAudio sends a audio.
	QueuedAudio QueuedMediaKind = "audio"
	// QueuedVoice sends a voice.
	QueuedVoice QueuedMediaKind = "voice"
	// QueuedVideoNote sends a video note.
	QueuedVideoNote QueuedMediaKind = "video_note"
	// QueuedSticker sends a sticker.
	QueuedSticker QueuedMediaKind = "sticker"
)

// QueuedAttachment references an existing Telegram file ID or a relative file
// on the configured private disk. The worker opens the file at delivery time;
// no io.Reader, URL, file content, or disk configuration is serialized.
type QueuedAttachment struct {
	Kind     QueuedMediaKind `json:"kind"`
	FileID   string          `json:"file_id,omitzero"`
	Path     string          `json:"path,omitzero"`
	Filename string          `json:"filename,omitzero"`
}

func (a QueuedAttachment) validate(n NotificationMessage) error {
	switch a.Kind {
	case QueuedPhoto, QueuedDocument, QueuedVideo, QueuedAnimation, QueuedAudio, QueuedVoice:
	case QueuedVideoNote, QueuedSticker:
		if n.Text != "" || n.HTML || n.ParseMode != "" {
			return invalidDelivery()
		}
	default:
		return invalidDelivery()
	}
	if n.WithoutPreview {
		return invalidDelivery()
	}
	if a.FileID != "" {
		if a.Path != "" || a.Filename != "" || len(a.FileID) > 1024 {
			return invalidDelivery()
		}
		for _, r := range a.FileID {
			if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '-' {
				return invalidDelivery()
			}
		}
		return nil
	}
	if a.Path == "." || len(a.Path) > 1024 || !fs.ValidPath(a.Path) || !safeFilename(a.Filename) {
		return invalidDelivery()
	}
	for _, segment := range strings.Split(a.Path, "/") {
		if !safeFilename(segment) {
			return invalidDelivery()
		}
	}
	return nil
}

func (a QueuedAttachment) send(ctx context.Context, target ChatClient, n NotificationMessage, disk *storage.Disk) error {
	m, err := n.buildMessage(true)
	if err != nil {
		return err
	}
	var file models.InputFile
	if a.FileID != "" {
		file = &models.InputFileString{Data: a.FileID}
	} else {
		if disk == nil {
			return invalidDelivery()
		}
		opened, err := disk.ReadStream(ctx, a.Path)
		if err != nil {
			return storageFailure(ctx, err)
		}
		// Read-only cleanup cannot change the confirmed delivery result.
		defer func() {
			if err := opened.Close(); err != nil {
				slog.WarnContext(ctx, "telegraph: queued attachment cleanup failed")
			}
		}()
		if opened.Size <= 0 || opened.Size > MaxUploadBytes {
			return invalidDelivery()
		}
		file = &models.InputFileUpload{Filename: a.Filename, Data: opened}
		return a.sendFile(ctx, target, m, file)
	}
	return a.sendFile(ctx, target, m, file)
}

func (a QueuedAttachment) sendFile(ctx context.Context, target ChatClient, m Message, file models.InputFile) error {
	var markup models.ReplyMarkup
	if m.hasKeyboard {
		k, err := m.keyboard.Markup()
		if err != nil {
			return err
		}
		markup = k
	}
	var reply *models.ReplyParameters
	if m.replyID != 0 {
		reply = &models.ReplyParameters{MessageID: m.replyID}
	}
	var err error
	switch a.Kind {
	case QueuedPhoto:
		_, err = target.SendPhoto(ctx, bot.SendPhotoParams{Photo: file, Caption: m.text, ParseMode: m.mode, MessageThreadID: m.threadID, DisableNotification: m.silent, ProtectContent: m.protectContent, ReplyParameters: reply, ReplyMarkup: markup})
	case QueuedDocument:
		_, err = target.SendDocument(ctx, bot.SendDocumentParams{Document: file, Caption: m.text, ParseMode: m.mode, MessageThreadID: m.threadID, DisableNotification: m.silent, ProtectContent: m.protectContent, ReplyParameters: reply, ReplyMarkup: markup})
	case QueuedVideo:
		_, err = target.SendVideo(ctx, bot.SendVideoParams{Video: file, Caption: m.text, ParseMode: m.mode, MessageThreadID: m.threadID, DisableNotification: m.silent, ProtectContent: m.protectContent, ReplyParameters: reply, ReplyMarkup: markup})
	case QueuedAnimation:
		_, err = target.SendAnimation(ctx, bot.SendAnimationParams{Animation: file, Caption: m.text, ParseMode: m.mode, MessageThreadID: m.threadID, DisableNotification: m.silent, ProtectContent: m.protectContent, ReplyParameters: reply, ReplyMarkup: markup})
	case QueuedAudio:
		_, err = target.SendAudio(ctx, bot.SendAudioParams{Audio: file, Caption: m.text, ParseMode: m.mode, MessageThreadID: m.threadID, DisableNotification: m.silent, ProtectContent: m.protectContent, ReplyParameters: reply, ReplyMarkup: markup})
	case QueuedVoice:
		_, err = target.SendVoice(ctx, bot.SendVoiceParams{Voice: file, Caption: m.text, ParseMode: m.mode, MessageThreadID: m.threadID, DisableNotification: m.silent, ProtectContent: m.protectContent, ReplyParameters: reply, ReplyMarkup: markup})
	case QueuedVideoNote:
		_, err = target.SendVideoNote(ctx, bot.SendVideoNoteParams{VideoNote: file, MessageThreadID: m.threadID, DisableNotification: m.silent, ProtectContent: m.protectContent, ReplyParameters: reply, ReplyMarkup: markup})
	case QueuedSticker:
		_, err = target.SendSticker(ctx, bot.SendStickerParams{Sticker: file, MessageThreadID: m.threadID, DisableNotification: m.silent, ProtectContent: m.protectContent, ReplyParameters: reply, ReplyMarkup: markup})
	default:
		return invalidDelivery()
	}
	return err
}

// Laravel Go v0.2.0 replaces any returned error matching a cancelled attempt's
// context error with context.Cause before interpreting queue.Fail. Preserve
// the delivery metadata without the context sentinel at that boundary, so an
// already attempted send cannot become retryable. Outside an attempt, keep
// the original error chain (including context.Canceled/DeadlineExceeded).
func terminalQueueFailure(ctx context.Context, err error) error {
	// Do not test ctx.Err() here: the parent can be cancelled after this
	// function returns but before the worker classifies the failure.
	if ctx != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) && inQueueAttempt(ctx) {
		var delivery *DeliveryError
		if errors.As(err, &delivery) {
			safe := *delivery
			safe.cause = nil
			err = &safe
		} else {
			err = &DeliveryError{Kind: CanceledError}
		}
	}
	return queue.Fail(err)
}

// AttemptOf is the only public attempt lookup in the pinned Laravel version;
// it explicitly panics outside a job. Recover only around that lookup, never
// around application or transport code. Called only on matching cancellation.
func inQueueAttempt(ctx context.Context) (active bool) {
	defer func() {
		if recover() != nil {
			active = false
		}
	}()
	return queue.AttemptOf(ctx) != nil
}
