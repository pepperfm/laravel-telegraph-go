package telegraph

import (
	"context"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// Message is an independent value builder; context is supplied at execution.
type Message struct {
	text                        string
	mode                        models.ParseMode
	withoutPreview, hasKeyboard bool
	keyboard                    Keyboard
	silent, protectContent      bool
	replyID, threadID           int
	invalid                     bool
}

// Text creates a plain-text message.
func Text(text string) Message { return Message{text: text} }

// HTML creates a message using Telegram HTML parse mode.
func HTML(text string) Message { return Message{text: text, mode: models.ParseModeHTML} }

// Markdown creates a message using Telegram's legacy Markdown parse mode.
func Markdown(text string) Message { return Message{text: text, mode: models.ParseModeMarkdownV1} }

// MarkdownV2 creates a message using Telegram MarkdownV2.
func MarkdownV2(text string) Message { return Message{text: text, mode: models.ParseModeMarkdown} }

// WithoutPreview disables link previews.
func (m Message) WithoutPreview() Message { m.withoutPreview = true; return m }

// Keyboard attaches an inline keyboard to the message.
func (m Message) Keyboard(k Keyboard) Message { m.keyboard = k; m.hasKeyboard = true; return m }

// Silent sends without notification sound.
func (m Message) Silent() Message { m.silent = true; return m }

// ProtectContent prevents forwarding and saving where supported by Telegram.
func (m Message) ProtectContent() Message { m.protectContent = true; return m }

// ReplyTo replies to a positive message ID in the target chat.
func (m Message) ReplyTo(id int) Message {
	m.replyID = id
	m.invalid = m.invalid || id <= 0
	return m
}

// InThread targets a positive forum topic or message thread ID.
func (m Message) InThread(id int) Message {
	m.threadID = id
	m.invalid = m.invalid || id <= 0
	return m
}

func (m Message) hasSendOptions() bool {
	return m.silent || m.protectContent || m.replyID != 0 || m.threadID != 0 || m.invalid
}

func (m Message) fields() (models.ParseMode, *models.LinkPreviewOptions, models.ReplyMarkup, error) {
	if m.invalid || !validMessageText(m.text) {
		return "", nil, nil, invalidDelivery()
	}
	var preview *models.LinkPreviewOptions
	if m.withoutPreview {
		disabled := true
		preview = &models.LinkPreviewOptions{IsDisabled: &disabled}
	}
	var markup models.ReplyMarkup
	if m.hasKeyboard {
		k, err := m.keyboard.Markup()
		if err != nil {
			return "", nil, nil, err
		}
		markup = k
	}
	return m.mode, preview, markup, nil
}

func validMessageText(text string) bool {
	return text != "" && utf8.ValidString(text) && !strings.ContainsRune(text, 0)
}

// ChatClient scopes messages to a chat ID, not a local database ID.
type ChatClient struct {
	client  *Client
	chatID  string
	invalid bool
}

// Chat accepts a decimal Telegram ID or channel username without float conversion.
func (c *Client) Chat(chatID string) ChatClient {
	return ChatClient{client: c, chatID: chatID, invalid: !validChatID(chatID)}
}

// ForChat verifies the stored chat belongs to the stored bot used by this client.
func (c *Client) ForChat(chat Chat) ChatClient {
	target := c.Chat(chat.ChatID)
	if c == nil || c.botID <= 0 || chat.TelegraphBotID != c.botID {
		target.invalid = true
	}
	return target
}
func validNumericChatID(id string) bool {
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n != 0 && strconv.FormatInt(n, 10) == id
}

func validChatID(id string) bool {
	if validNumericChatID(id) {
		return true
	}
	if len(id) < 2 || len(id) > 255 || id[0] != '@' {
		return false
	}
	for _, r := range id[1:] {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' {
			return false
		}
	}
	return true
}
func (c ChatClient) ready(ctx context.Context) error {
	if c.invalid {
		return invalidDelivery()
	}
	return c.client.ready(ctx)
}

// EditResult distinguishes a chat message from Telegram's inline true result.
type EditResult struct {
	Message *models.Message
	Inline  bool
}

// Numeric chat IDs must match the response. Usernames are resolved by
// Telegram and may be renamed; a numeric result is still required.
func matchesChat(m *models.Message, target string) bool {
	if !validMessage(m) {
		return false
	}
	id, err := strconv.ParseInt(target, 10, 64)
	return err != nil || int64(m.Chat.ID) == id
}

// A business chat can share its numeric ID with a different connection.
// Match the explicitly requested connection in addition to the chat.
func matchesMessageScope(m *models.Message, target, businessID string) bool {
	return matchesChat(m, target) && (businessID == "" || m.BusinessConnectionID == businessID)
}

func validMessage(m *models.Message) bool { return m != nil && m.ID > 0 && m.Chat.ID != 0 }
func badResult() error                    { return &DeliveryError{Kind: ProtocolError, Unknown: true} }

// Send sends a message once and returns the SDK's typed result.
func (c ChatClient) Send(ctx context.Context, m Message) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	mode, preview, markup, err := m.fields()
	if err != nil {
		return nil, err
	}
	params := bot.SendMessageParams{
		Text: m.text, ParseMode: mode, LinkPreviewOptions: preview, ReplyMarkup: markup,
		DisableNotification: m.silent, ProtectContent: m.protectContent, MessageThreadID: m.threadID,
	}
	if m.replyID != 0 {
		params.ReplyParameters = &models.ReplyParameters{MessageID: m.replyID}
	}
	return c.SendMessage(ctx, params)
}

// EditText edits a chat message. An omitted keyboard differs from an empty one.
func (c ChatClient) EditText(ctx context.Context, id int, m Message) (EditResult, error) {
	if err := c.ready(ctx); err != nil {
		return EditResult{}, err
	}
	params, err := m.editParams()
	if err != nil {
		return EditResult{}, err
	}
	params.MessageID = id
	return c.EditMessageText(ctx, params)
}

// ReplaceKeyboard replaces or clears a chat message keyboard.
func (c ChatClient) ReplaceKeyboard(ctx context.Context, id int, k Keyboard) (EditResult, error) {
	if err := c.ready(ctx); err != nil {
		return EditResult{}, err
	}
	markup, err := k.Markup()
	if err != nil {
		return EditResult{}, err
	}
	return c.EditMessageReplyMarkup(ctx, bot.EditMessageReplyMarkupParams{MessageID: id, ReplyMarkup: markup})
}

// EditInlineText edits an inline message; successful inline edits return true.
func (c *Client) EditInlineText(ctx context.Context, id string, m Message) (EditResult, error) {
	if err := c.ready(ctx); err != nil {
		return EditResult{}, err
	}
	params, err := m.editParams()
	if err != nil {
		return EditResult{}, err
	}
	params.InlineMessageID = id
	return c.EditInlineMessageText(ctx, params)
}

// ReplaceInlineKeyboard replaces or clears an inline message keyboard.
func (c *Client) ReplaceInlineKeyboard(ctx context.Context, id string, k Keyboard) (EditResult, error) {
	if err := c.ready(ctx); err != nil {
		return EditResult{}, err
	}
	markup, err := k.Markup()
	if err != nil {
		return EditResult{}, err
	}
	return c.EditInlineMessageReplyMarkup(ctx, bot.EditMessageReplyMarkupParams{InlineMessageID: id, ReplyMarkup: markup})
}

func (m Message) editParams() (bot.EditMessageTextParams, error) {
	if m.hasSendOptions() {
		return bot.EditMessageTextParams{}, invalidDelivery()
	}
	mode, preview, markup, err := m.fields()
	if err != nil {
		return bot.EditMessageTextParams{}, err
	}
	return bot.EditMessageTextParams{Text: m.text, ParseMode: mode, LinkPreviewOptions: preview, ReplyMarkup: markup}, nil
}

func edited(result *models.Message, err error, inline bool, id int, target, businessID string) (EditResult, error) {
	if err != nil {
		return EditResult{}, safeDelivery(err)
	}
	if inline && result == nil {
		return EditResult{Inline: true}, nil
	}
	if inline || !matchesMessageScope(result, target, businessID) || result.ID != id {
		return EditResult{}, badResult()
	}
	return EditResult{Message: result}, nil
}

// AnswerCallback acknowledges a callback query using the SDK's typed parameters.
func (c *Client) AnswerCallback(ctx context.Context, p bot.AnswerCallbackQueryParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !validText(p.CallbackQueryID) || !utf8.ValidString(p.Text) || strings.ContainsRune(p.Text, 0) || p.CacheTime < 0 {
		return invalidDelivery()
	}
	ok, err := c.sdk.AnswerCallbackQuery(ctx, &p)
	if err != nil {
		return safeDelivery(err)
	}
	if !ok {
		return badResult()
	}
	return nil
}
