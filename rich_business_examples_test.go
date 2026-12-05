package telegraph_test

import (
	"context"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	telegraph "github.com/pepperfm/laravel-telegraph-go"
)

func ExampleChatClient_SendRichMessage() {
	send := func(ctx context.Context, chat telegraph.ChatClient) (*models.Message, error) {
		return chat.SendRichMessage(ctx, bot.SendRichMessageParams{
			RichMessage:         models.InputRichMessage{HTML: "<h1>Update</h1><p>Hello</p>"},
			DisableNotification: true,
		})
	}
	_ = send
}

func ExampleChatClient_ReadBusinessMessage() {
	read := func(ctx context.Context, chat telegraph.ChatClient, connection string, messageID int) error {
		return chat.ReadBusinessMessage(ctx, bot.ReadBusinessMessageParams{
			BusinessConnectionID: connection,
			MessageID:            messageID,
		})
	}
	_ = read
}

func ExampleClient_DeleteBusinessMessages() {
	remove := func(ctx context.Context, client *telegraph.Client, connection string, ids []int) error {
		return client.DeleteBusinessMessages(ctx, bot.DeleteBusinessMessagesParams{
			BusinessConnectionID: connection,
			MessageIDs:           ids,
		})
	}
	_ = remove
}
