package telegraph_test

import (
	"context"

	telegraph "github.com/pepperfm/laravel-telegraph-go"
	"go.laravel.com"
)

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
