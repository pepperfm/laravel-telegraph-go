package telegraph

import (
	"context"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// EditForumTopic invokes the native SDK operation for this chat.
func (c ChatClient) EditForumTopic(ctx context.Context, p bot.EditForumTopicParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !c.acceptsChat(p.ChatID) || p.MessageThreadID <= 0 ||
		!validBoundedText(p.Name, 0, 128) ||
		(p.Name == "" && p.IconCustomEmojiID == "") ||
		(p.IconCustomEmojiID != "" && !validMessageText(p.IconCustomEmojiID)) {
		return invalidDelivery()
	}
	p.ChatID = c.chatID
	return deliveredOK(c.client.sdk.EditForumTopic(ctx, &p))
}

// CloseForumTopic invokes the native SDK operation for this chat.
func (c ChatClient) CloseForumTopic(ctx context.Context, threadID int) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if threadID <= 0 {
		return invalidDelivery()
	}
	p := bot.CloseForumTopicParams{ChatID: c.chatID, MessageThreadID: threadID}
	return deliveredOK(c.client.sdk.CloseForumTopic(ctx, &p))
}

// ReopenForumTopic invokes the native SDK operation for this chat.
func (c ChatClient) ReopenForumTopic(ctx context.Context, threadID int) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if threadID <= 0 {
		return invalidDelivery()
	}
	p := bot.ReopenForumTopicParams{ChatID: c.chatID, MessageThreadID: threadID}
	return deliveredOK(c.client.sdk.ReopenForumTopic(ctx, &p))
}

// DeleteForumTopic invokes the native SDK operation for this chat.
func (c ChatClient) DeleteForumTopic(ctx context.Context, threadID int) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if threadID <= 0 {
		return invalidDelivery()
	}
	p := bot.DeleteForumTopicParams{ChatID: c.chatID, MessageThreadID: threadID}
	return deliveredOK(c.client.sdk.DeleteForumTopic(ctx, &p))
}

// CreateForumTopic creates a forum topic and returns its native thread ID.
func (c ChatClient) CreateForumTopic(ctx context.Context, p bot.CreateForumTopicParams) (*models.ForumTopic, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if !c.acceptsChat(p.ChatID) || !validBoundedText(p.Name, 1, 128) || p.IconColor < 0 ||
		(p.IconCustomEmojiID != "" && !validMessageText(p.IconCustomEmojiID)) {
		return nil, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.CreateForumTopic(ctx, &p)
	if err != nil {
		return nil, safeDelivery(err)
	}
	if result == nil || result.MessageThreadID <= 0 || !validBoundedText(result.Name, 1, 128) {
		return nil, badResult()
	}
	return result, nil
}
