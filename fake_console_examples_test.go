package telegraph_test

import (
	"context"
	"errors"

	"github.com/go-telegram/bot/models"
	telegraph "github.com/pepperfm/laravel-telegraph-go"
	"go.laravel.com"
)

func ExampleNewFakeTransport() {
	run := func(ctx context.Context, bot telegraph.Bot) error {
		fake := telegraph.NewFakeTransport()
		err := fake.ReplyResult("sendMessage", models.Message{
			ID: 42, Date: 1, Chat: models.Chat{ID: 123, Type: models.ChatTypePrivate},
		})
		if err != nil {
			return err
		}
		client, err := telegraph.NewClientWithTransport(bot, 0, fake)
		if err != nil {
			return err
		}
		defer client.CloseIdleConnections()
		if _, err := client.Chat("123").Send(ctx, telegraph.Text("Hello")); err != nil {
			return err
		}
		if !fake.Sent("sendMessage", map[string]string{"chat_id": "123", "text": "Hello"}) {
			return errors.New("expected fixture message")
		}
		return nil
	}
	_ = run
}

func ExampleConsoleCommands() {
	var options laravel.Options
	options.Commands = append(options.Commands, telegraph.ConsoleCommands(nil)...)
}
