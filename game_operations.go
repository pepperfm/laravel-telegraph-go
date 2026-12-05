package telegraph

import (
	"context"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// SendGame sends an existing BotFather game to this chat.
func (c ChatClient) SendGame(ctx context.Context, p bot.SendGameParams) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if !c.validMediaScope(p.ChatID, p.MessageThreadID, 0, p.ReplyMarkup, p.ReplyParameters) ||
		!validMessageText(p.GameShorName) || !specialKeyboard(p.ReplyMarkup, false) {
		return nil, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.SendGame(ctx, &p)
	message, err := deliveredMessage(result, err, c.chatID, p.BusinessConnectionID)
	if err != nil {
		return nil, err
	}
	game := message.Game
	if game == nil || !validMessageText(game.Title) || !validMessageText(game.Description) || len(game.Photo) == 0 {
		return nil, badResult()
	}
	for _, photo := range game.Photo {
		if !validFileRef(photo.FileID) || !validFileRef(photo.FileUniqueID) {
			return nil, badResult()
		}
	}
	return message, nil
}
