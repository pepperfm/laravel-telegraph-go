package telegraph_test

import (
	"context"
	"time"

	"github.com/go-telegram/bot/models"
	telegraph "github.com/pepperfm/laravel-telegraph-go"
)

func ExampleNewClientWithOptions() {
	configure := func(ctx context.Context, storedBot telegraph.Bot) error {
		c, err := telegraph.NewClientWithOptions(storedBot, telegraph.ClientOptions{
			Timeout:        10 * time.Second,
			PollTimeout:    30 * time.Second,
			AllowedUpdates: []string{models.AllowedUpdateMessage, models.AllowedUpdateInlineQuery},
		})
		if err != nil {
			return err
		}
		defer c.CloseIdleConnections()
		_, err = c.Initialize(ctx)
		return err
	}
	_ = configure
}

func ExampleWebhook_RegisterUpdate() {
	register := func(h *telegraph.Webhook) error {
		return h.RegisterUpdate("inline_query", func(u *models.Update) bool {
			return u.InlineQuery != nil
		}, func(ctx context.Context, e telegraph.UpdateContext) error {
			return ctx.Err()
		})
	}
	_ = register
}
