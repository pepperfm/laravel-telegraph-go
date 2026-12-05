package telegraph

import (
	"context"
	"strconv"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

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
