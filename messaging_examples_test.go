package telegraph_test

import (
	"context"
	"fmt"
	"time"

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
