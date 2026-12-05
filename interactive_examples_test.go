package telegraph_test

import (
	"context"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	telegraph "github.com/pepperfm/laravel-telegraph-go"
)

func ExampleChatClient_SendPoll() {
	send := func(ctx context.Context, chat telegraph.ChatClient) (*models.Message, error) {
		anonymous := false
		return chat.SendPoll(ctx, bot.SendPollParams{
			Question:         "Which answer is correct?",
			Type:             "quiz",
			Options:          []models.InputPollOption{{Text: "A"}, {Text: "B"}},
			CorrectOptionIDs: []int{0},
			IsAnonymous:      &anonymous,
		})
	}
	_ = send
}

func ExampleClient_AnswerInlineQuery() {
	answer := func(ctx context.Context, client *telegraph.Client, queryID string) error {
		return client.AnswerInlineQuery(ctx, bot.AnswerInlineQueryParams{
			InlineQueryID: queryID,
			DisableCache:  true,
			IsPersonal:    true,
			Results: []models.InlineQueryResult{
				&models.InlineQueryResultArticle{
					ID: "example", Title: "Help",
					InputMessageContent: models.InputTextMessageContent{MessageText: "Help"},
				},
			},
		})
	}
	_ = answer
}

func ExampleChatClient_SendInvoice() {
	send := func(ctx context.Context, chat telegraph.ChatClient, orderID string) (*models.Message, error) {
		return chat.SendInvoice(ctx, bot.SendInvoiceParams{
			Title:       "Order",
			Description: "Example order",
			Payload:     orderID,
			Currency:    "XTR",
			Prices:      []models.LabeledPrice{{Label: "Item", Amount: 10}},
		})
	}
	_ = send
}

func ExampleChatClient_SendGame() {
	send := func(ctx context.Context, chat telegraph.ChatClient) (*models.Message, error) {
		return chat.SendGame(ctx, bot.SendGameParams{GameShorName: "example_game"})
	}
	_ = send
}
