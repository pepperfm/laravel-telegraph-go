package telegraph_test

import (
	"context"

	telegraph "github.com/pepperfm/laravel-telegraph-go"
	"go.laravel.com"
)

func ExampleNewWebhook() {
	configure := func(botID int64, secret string) (laravel.Routes, error) {
		hook, err := telegraph.NewWebhook(telegraph.WebhookConfig{BotID: botID, Secret: secret},
			telegraph.Command("start", func(ctx context.Context, e telegraph.UpdateContext) error {
				_, err := e.Reply(ctx, telegraph.Text("Welcome"))
				return err
			}),
			telegraph.Action("open", func(ctx context.Context, e telegraph.UpdateContext) error {
				if _, err := e.ReplaceKeyboard(ctx, telegraph.NewKeyboard()); err != nil {
					return err
				}
				return e.Answer(ctx, "Done", false)
			}),
		)
		if err != nil {
			return laravel.Routes{}, err
		}
		return laravel.Routes{Bare: hook.Routes}, nil
	}
	// Compile only; never start an external server.
	_ = configure
}
