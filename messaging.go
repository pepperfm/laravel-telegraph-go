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

// telegramChatID accepts the canonical string and integer forms of SDK chat IDs.
func telegramChatID(id any) (string, bool) {
	var value string
	switch v := id.(type) {
	case string:
		value = v
	case int:
		value = strconv.Itoa(v)
	case int64:
		value = strconv.FormatInt(v, 10)
	default:
		return "", false
	}
	return value, validChatID(value)
}

// A caller may omit ChatID or supply the same target, never override the scope.
func (c ChatClient) acceptsChat(id any) bool {
	if id == nil {
		return true
	}
	value, ok := telegramChatID(id)
	return ok && value == c.chatID
}

func validReplyMarkup(markup models.ReplyMarkup, inlineOnly bool) bool {
	switch m := markup.(type) {
	case nil:
		return true
	case models.InlineKeyboardMarkup:
		return m.InlineKeyboard != nil && !m.ForceReply
	case *models.InlineKeyboardMarkup:
		return m != nil && m.InlineKeyboard != nil && !m.ForceReply
	case models.ReplyKeyboardMarkup:
		return !inlineOnly && len(m.Keyboard) > 0 && !m.ForceReply
	case *models.ReplyKeyboardMarkup:
		return !inlineOnly && m != nil && len(m.Keyboard) > 0 && !m.ForceReply
	case models.ReplyKeyboardRemove:
		return !inlineOnly && m.RemoveKeyboard
	case *models.ReplyKeyboardRemove:
		return !inlineOnly && m != nil && m.RemoveKeyboard
	case models.ForceReply:
		return !inlineOnly && m.ForceReply
	case *models.ForceReply:
		return !inlineOnly && m != nil && m.ForceReply
	default:
		return false
	}
}

func validReplyParameters(p *models.ReplyParameters) bool {
	if p == nil {
		return true
	}
	if p.MessageID <= 0 || p.EphemeralMessageID != 0 {
		return false
	}
	if p.ChatID != nil {
		_, ok := telegramChatID(p.ChatID)
		return ok
	}
	return true
}

func deliveredMessage(result *models.Message, err error, target, businessID string) (*models.Message, error) {
	if err != nil {
		return nil, safeDelivery(err)
	}
	if !matchesMessageScope(result, target, businessID) {
		return nil, badResult()
	}
	return result, nil
}

func deliveredOK(ok bool, err error) error {
	if err != nil {
		return safeDelivery(err)
	}
	if !ok {
		return badResult()
	}
	return nil
}

// SendMessage sends native SDK parameters to this chat. The caller retains
// ownership of nested SDK data and must not mutate it during the call.
func (c ChatClient) SendMessage(ctx context.Context, p bot.SendMessageParams) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if !c.acceptsChat(p.ChatID) || !validMessageText(p.Text) || p.MessageThreadID < 0 ||
		p.DirectMessagesTopicID < 0 || !validReplyMarkup(p.ReplyMarkup, false) || !validReplyParameters(p.ReplyParameters) {
		return nil, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.SendMessage(ctx, &p)
	return deliveredMessage(result, err, c.chatID, p.BusinessConnectionID)
}

// EditMessageText edits a chat message using native SDK text and markup parameters.
func (c ChatClient) EditMessageText(ctx context.Context, p bot.EditMessageTextParams) (EditResult, error) {
	if err := c.ready(ctx); err != nil {
		return EditResult{}, err
	}
	if !c.acceptsChat(p.ChatID) || p.MessageID <= 0 || p.InlineMessageID != "" || p.RichMessage != nil ||
		!validMessageText(p.Text) || !validReplyMarkup(p.ReplyMarkup, true) {
		return EditResult{}, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.EditMessageText(ctx, &p)
	return edited(result, err, false, p.MessageID, c.chatID, p.BusinessConnectionID)
}

// EditInlineMessageText edits an inline message without a chat or message ID.
func (c *Client) EditInlineMessageText(ctx context.Context, p bot.EditMessageTextParams) (EditResult, error) {
	if err := c.ready(ctx); err != nil {
		return EditResult{}, err
	}
	if p.ChatID != nil || p.MessageID != 0 || p.BusinessConnectionID != "" || p.RichMessage != nil ||
		!validText(p.InlineMessageID) || !validMessageText(p.Text) || !validReplyMarkup(p.ReplyMarkup, true) {
		return EditResult{}, invalidDelivery()
	}
	result, err := c.sdk.EditMessageText(ctx, &p)
	return edited(result, err, true, 0, "", "")
}

// EditMessageReplyMarkup replaces the inline markup of a chat message.
// Omitted markup is passed through; an explicit empty slice requests removal.
func (c ChatClient) EditMessageReplyMarkup(ctx context.Context, p bot.EditMessageReplyMarkupParams) (EditResult, error) {
	if err := c.ready(ctx); err != nil {
		return EditResult{}, err
	}
	if !c.acceptsChat(p.ChatID) || p.MessageID <= 0 || p.InlineMessageID != "" || !validReplyMarkup(p.ReplyMarkup, true) {
		return EditResult{}, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.EditMessageReplyMarkup(ctx, &p)
	return edited(result, err, false, p.MessageID, c.chatID, p.BusinessConnectionID)
}

// EditInlineMessageReplyMarkup replaces the inline markup of an inline message.
func (c *Client) EditInlineMessageReplyMarkup(ctx context.Context, p bot.EditMessageReplyMarkupParams) (EditResult, error) {
	if err := c.ready(ctx); err != nil {
		return EditResult{}, err
	}
	if p.ChatID != nil || p.MessageID != 0 || p.BusinessConnectionID != "" ||
		!validText(p.InlineMessageID) || !validReplyMarkup(p.ReplyMarkup, true) {
		return EditResult{}, invalidDelivery()
	}
	result, err := c.sdk.EditMessageReplyMarkup(ctx, &p)
	return edited(result, err, true, 0, "", "")
}

// DeleteMessage deletes the specified message in this chat.
func (c ChatClient) DeleteMessage(ctx context.Context, id int) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if id <= 0 {
		return invalidDelivery()
	}
	return deliveredOK(c.client.sdk.DeleteMessage(ctx, &bot.DeleteMessageParams{ChatID: c.chatID, MessageID: id}))
}

// DeleteMessages deletes one to 100 explicitly specified messages in this chat.
func (c ChatClient) DeleteMessages(ctx context.Context, ids []int) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !validDeleteMessageIDs(ids) {
		return invalidDelivery()
	}
	return deliveredOK(c.client.sdk.DeleteMessages(ctx, &bot.DeleteMessagesParams{ChatID: c.chatID, MessageIDs: ids}))
}

func validDeleteMessageIDs(ids []int) bool {
	if len(ids) == 0 || len(ids) > 100 {
		return false
	}
	for _, id := range ids {
		if id <= 0 {
			return false
		}
	}
	return true
}

// PinChatMessage pins an explicit message, optionally without notification.
func (c ChatClient) PinChatMessage(ctx context.Context, p bot.PinChatMessageParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !c.acceptsChat(p.ChatID) || p.MessageID <= 0 {
		return invalidDelivery()
	}
	p.ChatID = c.chatID
	return deliveredOK(c.client.sdk.PinChatMessage(ctx, &p))
}

// UnpinChatMessage unpins an explicit message in this chat.
func (c ChatClient) UnpinChatMessage(ctx context.Context, id int) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if id <= 0 {
		return invalidDelivery()
	}
	return deliveredOK(c.client.sdk.UnpinChatMessage(ctx, &bot.UnpinChatMessageParams{ChatID: c.chatID, MessageID: id}))
}

// UnpinAllChatMessages explicitly unpins all messages in this chat.
func (c ChatClient) UnpinAllChatMessages(ctx context.Context) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	return deliveredOK(c.client.sdk.UnpinAllChatMessages(ctx, &bot.UnpinAllChatMessagesParams{ChatID: c.chatID}))
}

// ForwardMessage forwards a message from an explicitly specified source chat.
func (c ChatClient) ForwardMessage(ctx context.Context, p bot.ForwardMessageParams) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	_, sourceOK := telegramChatID(p.FromChatID)
	if !c.acceptsChat(p.ChatID) || !sourceOK || p.MessageID <= 0 || p.MessageThreadID < 0 || p.DirectMessagesTopicID < 0 {
		return nil, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.ForwardMessage(ctx, &p)
	return deliveredMessage(result, err, c.chatID, "")
}

// CopyMessage copies a message into this chat, returning the SDK message ID.
func (c ChatClient) CopyMessage(ctx context.Context, p bot.CopyMessageParams) (*models.MessageID, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	_, sourceOK := telegramChatID(p.FromChatID)
	if !c.acceptsChat(p.ChatID) || !sourceOK || p.MessageID <= 0 || p.MessageThreadID < 0 ||
		p.DirectMessagesTopicID < 0 || !validReplyMarkup(p.ReplyMarkup, false) || !validReplyParameters(p.ReplyParameters) {
		return nil, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.CopyMessage(ctx, &p)
	if err != nil {
		return nil, safeDelivery(err)
	}
	if result == nil || result.ID <= 0 {
		return nil, badResult()
	}
	return result, nil
}
