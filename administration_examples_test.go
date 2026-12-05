package telegraph_test

import (
	"context"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	telegraph "github.com/pepperfm/laravel-telegraph-go"
)

func ExampleChatClient_BanChatMember() {
	ban := func(ctx context.Context, chat telegraph.ChatClient, userID int64, until int) error {
		return chat.BanChatMember(ctx, bot.BanChatMemberParams{
			UserID: userID, UntilDate: until, RevokeMessages: true,
		})
	}
	_ = ban
}

func ExampleChatClient_CreateForumTopic() {
	create := func(ctx context.Context, chat telegraph.ChatClient) (*models.ForumTopic, error) {
		return chat.CreateForumTopic(ctx, bot.CreateForumTopicParams{Name: "Support"})
	}
	_ = create
}

func ExampleClient_SetMyCommands() {
	register := func(ctx context.Context, client *telegraph.Client) error {
		return client.SetMyCommands(ctx, bot.SetMyCommandsParams{
			Commands:     []models.BotCommand{{Command: "help", Description: "Help"}},
			Scope:        &models.BotCommandScopeAllPrivateChats{},
			LanguageCode: "en",
		})
	}
	_ = register
}
