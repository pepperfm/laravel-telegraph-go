package telegraph_test

import (
	"context"

	telegraph "github.com/pepperfm/laravel-telegraph-go"
	"go.laravel.com"
	"go.laravel.com/notification"
)

type exampleRecipient struct{ route telegraph.NotificationRoute }

func (r exampleRecipient) TelegramRoute() telegraph.NotificationRoute { return r.route }

type exampleNotice struct{ message telegraph.NotificationMessage }

func (n exampleNotice) Messages(exampleRecipient) (notification.Messages, error) {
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
