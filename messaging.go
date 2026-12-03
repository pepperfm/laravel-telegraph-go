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
	text                              string
	html, withoutPreview, hasKeyboard bool
	keyboard                          Keyboard
}

// Text creates a plain-text message.
func Text(text string) Message { return Message{text: text} }

// HTML creates a message using Telegram HTML parse mode.
func HTML(text string) Message { return Message{text: text, html: true} }

// WithoutPreview disables link previews.
func (m Message) WithoutPreview() Message { m.withoutPreview = true; return m }

// Keyboard attaches an inline keyboard to the message.
func (m Message) Keyboard(k Keyboard) Message { m.keyboard = k; m.hasKeyboard = true; return m }

func (m Message) fields() (models.ParseMode, *models.LinkPreviewOptions, models.ReplyMarkup, error) {
	if m.text == "" || !utf8.ValidString(m.text) || strings.ContainsRune(m.text, 0) {
		return "", nil, nil, invalidDelivery()
	}
	var mode models.ParseMode
	if m.html {
		mode = models.ParseMode("HTML")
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
	return mode, preview, markup, nil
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
	result, err := c.client.sdk.SendMessage(ctx, &bot.SendMessageParams{ChatID: c.chatID, Text: m.text, ParseMode: mode, LinkPreviewOptions: preview, ReplyMarkup: markup})
	if err != nil {
		return nil, safeDelivery(err)
	}
	if !matchesChat(result, c.chatID) {
		return nil, badResult()
	}
	return result, nil
}

// EditText edits a chat message. An omitted keyboard differs from an empty one.
func (c ChatClient) EditText(ctx context.Context, id int, m Message) (EditResult, error) {
	if err := c.ready(ctx); err != nil {
		return EditResult{}, err
	}
	if id <= 0 {
		return EditResult{}, invalidDelivery()
	}
	return c.client.editText(ctx, &bot.EditMessageTextParams{ChatID: c.chatID, MessageID: id}, m, false)
}

// ReplaceKeyboard replaces or clears a chat message keyboard.
func (c ChatClient) ReplaceKeyboard(ctx context.Context, id int, k Keyboard) (EditResult, error) {
	if err := c.ready(ctx); err != nil {
		return EditResult{}, err
	}
	if id <= 0 {
		return EditResult{}, invalidDelivery()
	}
	return c.client.editKeyboard(ctx, &bot.EditMessageReplyMarkupParams{ChatID: c.chatID, MessageID: id}, k, false)
}

// EditInlineText edits an inline message; successful inline edits return true.
func (c *Client) EditInlineText(ctx context.Context, id string, m Message) (EditResult, error) {
	if err := c.ready(ctx); err != nil {
		return EditResult{}, err
	}
	if !validText(id) {
		return EditResult{}, invalidDelivery()
	}
	return c.editText(ctx, &bot.EditMessageTextParams{InlineMessageID: id}, m, true)
}

// ReplaceInlineKeyboard replaces or clears an inline message keyboard.
func (c *Client) ReplaceInlineKeyboard(ctx context.Context, id string, k Keyboard) (EditResult, error) {
	if err := c.ready(ctx); err != nil {
		return EditResult{}, err
	}
	if !validText(id) {
		return EditResult{}, invalidDelivery()
	}
	return c.editKeyboard(ctx, &bot.EditMessageReplyMarkupParams{InlineMessageID: id}, k, true)
}
func (c *Client) editText(ctx context.Context, p *bot.EditMessageTextParams, m Message, inline bool) (EditResult, error) {
	mode, preview, markup, err := m.fields()
	if err != nil {
		return EditResult{}, err
	}
	p.Text, p.ParseMode, p.LinkPreviewOptions, p.ReplyMarkup = m.text, mode, preview, markup
	result, err := c.sdk.EditMessageText(ctx, p)
	return edited(result, err, inline, p.MessageID, p.ChatID)
}
func (c *Client) editKeyboard(ctx context.Context, p *bot.EditMessageReplyMarkupParams, k Keyboard, inline bool) (EditResult, error) {
	markup, err := k.Markup()
	if err != nil {
		return EditResult{}, err
	}
	p.ReplyMarkup = markup
	result, err := c.sdk.EditMessageReplyMarkup(ctx, p)
	return edited(result, err, inline, p.MessageID, p.ChatID)
}
func edited(result *models.Message, err error, inline bool, id int, target any) (EditResult, error) {
	if err != nil {
		return EditResult{}, safeDelivery(err)
	}
	if inline && result == nil {
		return EditResult{Inline: true}, nil
	}
	chatID, ok := target.(string)
	if inline || !ok || !matchesChat(result, chatID) || result.ID != id {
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
