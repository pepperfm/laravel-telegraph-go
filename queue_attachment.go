package telegraph

import (
	"context"
	"io/fs"
	"log/slog"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"go.laravel.com/storage"
)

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
