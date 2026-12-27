package telegraph_test

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/go-telegram/bot/models"
	telegraph "github.com/pepperfm/laravel-telegraph-go"
	"go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/notification"
	"go.laravel.com/storage"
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

func ExampleWebhook_StartPolling() {
	run := func(ctx context.Context, botID int64, secret string, handler telegraph.UpdateHandler) error {
		router, err := telegraph.NewWebhookWithOptions(
			telegraph.WebhookConfig{BotID: botID, Secret: secret},
			telegraph.WebhookOptions{Client: telegraph.ClientOptions{
				PollTimeout:    30 * time.Second,
				AllowedUpdates: []string{models.AllowedUpdateMessage, models.AllowedUpdateCallbackQuery},
			}},
			telegraph.Command("start", handler),
		)
		if err != nil {
			return err
		}
		return router.StartPolling(ctx)
	}
	_ = run
}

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

type exampleRecipient struct{ route telegraph.NotificationRoute }

func (r exampleRecipient) TelegramRoute() telegraph.NotificationRoute { return r.route }

type exampleNotice struct{ message telegraph.NotificationMessage }

func (n exampleNotice) Messages(context.Context, exampleRecipient) (notification.Messages, error) {
	return notification.Messages{Channels: []any{n.message}}, nil
}

func ExampleNewNotificationChannel() {
	configure := func(options *laravel.Options) {
		options.NotificationChannels = append(options.NotificationChannels, telegraph.NewNotificationChannel(nil))
	}
	send := func(ctx context.Context, route telegraph.NotificationRoute) error {
		m, err := telegraph.NewNotificationMessage(telegraph.Text("Notice").Keyboard(telegraph.NewKeyboard().Row(telegraph.NewButton("Open").Action("open"))))
		if err != nil {
			return err
		}
		return notification.Send(ctx, exampleNotice{m}, exampleRecipient{route})
	}
	// Compile only; never contact Telegram.
	_, _ = configure, send
}

func ExampleNewWithQueue() {
	configure := func(options *laravel.Options) {
		options.Packages = append(options.Packages, telegraph.NewWithQueue(telegraph.QueueOptions{}))
	}
	dispatch := func(ctx context.Context, route telegraph.NotificationRoute) error {
		n, err := telegraph.NewNotificationMessage(telegraph.MarkdownV2("*Notice*").Silent())
		if err != nil {
			return err
		}
		job, err := telegraph.NewQueuedRequest(route, n, nil)
		if err != nil {
			return err
		}
		_, err = job.Dispatch(ctx)
		return err
	}
	_, _ = configure, dispatch
}

func ExampleNewQueuedRequest() {
	request := func(route telegraph.NotificationRoute) (telegraph.QueuedRequest, error) {
		return telegraph.NewQueuedRequest(route,
			telegraph.NotificationMessage{Text: "Report"},
			&telegraph.QueuedAttachment{Kind: telegraph.QueuedDocument, Path: "reports/current.pdf", Filename: "report.pdf"})
	}
	_ = request
}

func ExampleNewFileStorage() {
	type ChatState struct {
		Step int
	}
	save := func(ctx context.Context, chat telegraph.Chat) error {
		scope, err := telegraph.ChatScope(chat)
		if err != nil {
			return err
		}
		state, err := telegraph.NewFileStorage[ChatState](scope, storage.From(ctx))
		if err != nil {
			return err
		}
		return state.Set(ctx, "state", ChatState{Step: 1})
	}
	_ = save
}

func ExampleNewCacheStorage() {
	read := func(ctx context.Context, botID, userID int64) (int, bool, error) {
		scope, err := telegraph.UserScope(botID, userID)
		if err != nil {
			return 0, false, err
		}
		state, err := telegraph.NewCacheStorage[int](scope, cache.From(ctx), time.Hour)
		if err != nil {
			return 0, false, err
		}
		return state.Get(ctx, "step")
	}
	_ = read
}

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

func ExampleTelegraph_Register() {
	configure := func(options *laravel.Options, webhook *telegraph.Webhook) {
		options.Packages = append(options.Packages, telegraph.NewWithQueue(telegraph.QueueOptions{}))
		options.Register = func(r *laravel.Registrar) error {
			r.Bare(webhook.Routes)
			r.NotificationChannels(telegraph.NewNotificationChannel(nil))
			r.Commands(telegraph.ConsoleCommands(nil)...)
			return nil
		}
	}
	store := func(ctx context.Context) (*telegraph.Store, error) {
		return telegraph.From(ctx).Store(ctx)
	}
	_, _ = configure, store
}

func ExampleDeliveryError() {
	report := func(err error) {
		var delivery *telegraph.DeliveryError
		if errors.As(err, &delivery) {
			slog.Info("telegram delivery", "kind", delivery.Kind, "code", delivery.Code, "unknown", delivery.Unknown)
		}
	}
	_ = report
}
