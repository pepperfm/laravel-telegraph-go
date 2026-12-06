package telegraph_test

import (
	"context"
	"errors"
	"log/slog"

	telegraph "github.com/pepperfm/laravel-telegraph-go"
	"go.laravel.com"
)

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
