package telegraph

import (
	"context"
	"strconv"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// UpdateContext contains SDK models for the incoming event and its persisted
// bot. StoredChat is nil for an unknown or inline-only chat. A missing sender
// or inaccessible callback message is represented explicitly, not fabricated.
type UpdateContext struct {
	Update              *models.Update
	Bot                 Bot
	Message             *models.Message
	InaccessibleMessage *models.InaccessibleMessage
	From                *models.User
	Chat                *models.Chat
	StoredChat          *Chat
	Command             string
	Parameter           string
	Callback            *Callback
	Client              *Client
	store               webhookStore
}

// AssociateChat explicitly associates the event's chat with its bot.
// Call only after application-specific authorization.
func (e UpdateContext) AssociateChat(ctx context.Context, name *string) (Chat, bool, error) {
	if e.store == nil || e.Chat == nil || e.Chat.ID == 0 || e.Bot.ID <= 0 {
		return Chat{}, false, ErrInvalidInput
	}
	return e.store.FirstOrCreateChat(ctx, e.Bot.ID, strconv.FormatInt(e.Chat.ID, 10), name)
}

// Reply sends a new message to the event's chat. Inline-only events cannot reply.
func (e UpdateContext) Reply(ctx context.Context, m Message) (*models.Message, error) {
	if e.Chat == nil || e.Client == nil {
		return nil, invalidDelivery()
	}
	return e.Client.Chat(strconv.FormatInt(e.Chat.ID, 10)).Send(ctx, m)
}

// EditText edits the accessible message or inline message for a callback.
func (e UpdateContext) EditText(ctx context.Context, m Message) (EditResult, error) {
	if e.Client == nil || e.Update == nil || e.Update.CallbackQuery == nil {
		return EditResult{}, invalidDelivery()
	}
	if q := e.Update.CallbackQuery; q.InlineMessageID != "" {
		return e.Client.EditInlineText(ctx, q.InlineMessageID, m)
	}
	if e.Message == nil || e.Chat == nil {
		return EditResult{}, invalidDelivery()
	}
	return e.Client.Chat(strconv.FormatInt(e.Chat.ID, 10)).EditText(ctx, e.Message.ID, m)
}

// ReplaceKeyboard replaces or clears the callback's accessible or inline keyboard.
func (e UpdateContext) ReplaceKeyboard(ctx context.Context, k Keyboard) (EditResult, error) {
	if e.Client == nil || e.Update == nil || e.Update.CallbackQuery == nil {
		return EditResult{}, invalidDelivery()
	}
	if q := e.Update.CallbackQuery; q.InlineMessageID != "" {
		return e.Client.ReplaceInlineKeyboard(ctx, q.InlineMessageID, k)
	}
	if e.Message == nil || e.Chat == nil {
		return EditResult{}, invalidDelivery()
	}
	return e.Client.Chat(strconv.FormatInt(e.Chat.ID, 10)).ReplaceKeyboard(ctx, e.Message.ID, k)
}

// Answer acknowledges the callback with optional text and alert.
func (e UpdateContext) Answer(ctx context.Context, text string, alert bool) error {
	if e.Client == nil || e.Update == nil || e.Update.CallbackQuery == nil {
		return invalidDelivery()
	}
	return e.Client.AnswerCallback(ctx, bot.AnswerCallbackQueryParams{CallbackQueryID: e.Update.CallbackQuery.ID, Text: text, ShowAlert: alert})
}
