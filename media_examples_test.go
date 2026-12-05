package telegraph_test

import (
	"context"
	"io"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	telegraph "github.com/pepperfm/laravel-telegraph-go"
)

func ExampleChatClient_SendPhoto() {
	send := func(ctx context.Context, chat telegraph.ChatClient, source io.Reader) (*models.Message, error) {
		return chat.SendPhoto(ctx, bot.SendPhotoParams{
			Photo:   &models.InputFileUpload{Filename: "photo.jpg", Data: source},
			Caption: "<b>Photo</b>", ParseMode: models.ParseModeHTML,
		})
	}
	_ = send // Compile only; never execute against Telegram.
}

func ExampleChatClient_SendMediaGroup() {
	send := func(ctx context.Context, chat telegraph.ChatClient) ([]*models.Message, error) {
		return chat.SendMediaGroup(ctx, bot.SendMediaGroupParams{Media: []models.InputMedia{
			&models.InputMediaPhoto{Media: "photo-id"},
			&models.InputMediaVideo{Media: "video-id"},
		}})
	}
	_ = send
}

func ExampleClient_DownloadFile() {
	store := func(ctx context.Context, client *telegraph.Client, dst io.Writer) (int64, error) {
		return client.DownloadFile(ctx, "file-id", dst)
	}
	_ = store
}
