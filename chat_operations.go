package telegraph

import (
	"context"

	"github.com/go-telegram/bot"
)

// SendChatAction invokes the native SDK operation for this chat.
func (c ChatClient) SendChatAction(ctx context.Context, p bot.SendChatActionParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !c.acceptsChat(p.ChatID) || p.MessageThreadID < 0 || !validChatAction(p.Action) {
		return invalidDelivery()
	}
	p.ChatID = c.chatID
	return deliveredOK(c.client.sdk.SendChatAction(ctx, &p))
}

// SetChatTitle invokes the native SDK operation for this chat.
func (c ChatClient) SetChatTitle(ctx context.Context, p bot.SetChatTitleParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !c.acceptsChat(p.ChatID) || !validBoundedText(p.Title, 1, 128) {
		return invalidDelivery()
	}
	p.ChatID = c.chatID
	return deliveredOK(c.client.sdk.SetChatTitle(ctx, &p))
}

// SetChatDescription invokes the native SDK operation for this chat.
func (c ChatClient) SetChatDescription(ctx context.Context, p bot.SetChatDescriptionParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !c.acceptsChat(p.ChatID) || !validBoundedText(p.Description, 0, 255) {
		return invalidDelivery()
	}
	p.ChatID = c.chatID
	return deliveredOK(c.client.sdk.SetChatDescription(ctx, &p))
}

// DeleteChatPhoto invokes the native SDK operation for this chat.
func (c ChatClient) DeleteChatPhoto(ctx context.Context) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	p := bot.DeleteChatPhotoParams{ChatID: c.chatID}
	return deliveredOK(c.client.sdk.DeleteChatPhoto(ctx, &p))
}

// LeaveChat invokes the native SDK operation for this chat.
func (c ChatClient) LeaveChat(ctx context.Context) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	p := bot.LeaveChatParams{ChatID: c.chatID}
	return deliveredOK(c.client.sdk.LeaveChat(ctx, &p))
}

// ApproveChatJoinRequest invokes the native SDK operation for this chat.
func (c ChatClient) ApproveChatJoinRequest(ctx context.Context, userID int64) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if userID <= 0 {
		return invalidDelivery()
	}
	p := bot.ApproveChatJoinRequestParams{ChatID: c.chatID, UserID: userID}
	return deliveredOK(c.client.sdk.ApproveChatJoinRequest(ctx, &p))
}

// DeclineChatJoinRequest invokes the native SDK operation for this chat.
func (c ChatClient) DeclineChatJoinRequest(ctx context.Context, userID int64) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if userID <= 0 {
		return invalidDelivery()
	}
	p := bot.DeclineChatJoinRequestParams{ChatID: c.chatID, UserID: userID}
	return deliveredOK(c.client.sdk.DeclineChatJoinRequest(ctx, &p))
}
