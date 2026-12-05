package telegraph_test

import (
	"context"
	"fmt"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	telegraph "github.com/pepperfm/laravel-telegraph-go"
)

func ExampleClient() {
	send := func(ctx context.Context, b telegraph.Bot, c telegraph.Chat) (*models.Message, error) {
		client, err := telegraph.NewClient(b, 10*time.Second)
		if err != nil {
			return nil, err
		}
		defer client.CloseIdleConnections()
		keyboard := telegraph.NewKeyboard().Row(
			telegraph.NewButton("Open").Action("open").Param("id", "123"),
			telegraph.NewButton("Site").URL("https://example.com"),
		)
		return client.ForChat(c).Send(ctx, telegraph.HTML("<b>Hello</b>").WithoutPreview().Keyboard(keyboard))
	}
	// Compile only; never execute against Telegram.
	_ = send
}

func ExampleEncodeCallback() {
	encoded, err := telegraph.EncodeCallback("open", telegraph.CallbackParam{Key: "id", Value: "123"})
	if err != nil {
		fmt.Println("invalid")
		return
	}
	fmt.Println(encoded)
	// Output: action:open;id:123
}

func ExampleChatClient_SendMessage() {
	send := func(ctx context.Context, chat telegraph.ChatClient) (*models.Message, error) {
		return chat.SendMessage(ctx, bot.SendMessageParams{
			Text: "Choose",
			ReplyMarkup: models.ReplyKeyboardMarkup{
				Keyboard:       [][]models.KeyboardButton{{{Text: "Contact", RequestContact: true}}},
				ResizeKeyboard: true,
			},
		})
	}
	_ = send // Compile only; never execute against Telegram.
}

func ExampleMarkdownV2() {
	send := func(ctx context.Context, chat telegraph.ChatClient) (*models.Message, error) {
		return chat.Send(ctx, telegraph.MarkdownV2("*Hello*").Silent().ProtectContent().InThread(7).ReplyTo(42).WithoutPreview())
	}
	_ = send
}

func ExampleChatClient_CopyMessage() {
	copyMessage := func(ctx context.Context, chat telegraph.ChatClient) (*models.MessageID, error) {
		return chat.CopyMessage(ctx, bot.CopyMessageParams{FromChatID: "@source", MessageID: 42})
	}
	_ = copyMessage
}
