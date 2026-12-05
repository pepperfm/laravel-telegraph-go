package telegraph

import (
	"context"
	"strconv"

	"github.com/go-telegram/bot"
)

// ReadBusinessMessage marks a message as read on the supplied business connection.
// The chat must have a positive numeric private-chat ID. ChatID may be zero or match the scoped chat.
func (c ChatClient) ReadBusinessMessage(ctx context.Context, p bot.ReadBusinessMessageParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	id, err := strconv.ParseInt(c.chatID, 10, 64)
	if err != nil || id <= 0 || (p.ChatID != 0 && p.ChatID != id) ||
		!validText(p.BusinessConnectionID) || p.MessageID <= 0 {
		return invalidDelivery()
	}
	p.ChatID = id
	return deliveredOK(c.client.sdk.ReadBusinessMessage(ctx, &p))
}

// DeleteBusinessMessages deletes one to 100 explicit message IDs from a single
// chat on the supplied business connection. Telegram checks the chat and rights.
func (c *Client) DeleteBusinessMessages(ctx context.Context, p bot.DeleteBusinessMessagesParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !validText(p.BusinessConnectionID) || !validDeleteMessageIDs(p.MessageIDs) {
		return invalidDelivery()
	}
	return deliveredOK(c.sdk.DeleteBusinessMessages(ctx, &p))
}
