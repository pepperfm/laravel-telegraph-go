package telegraph_test

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	telegraph "github.com/pepperfm/laravel-telegraph-go"
	"go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
)

// Compile-tested application registration; the application's own options
// provide its database URL and configuration.
func ExampleNew() {
	options := laravel.Options{
		Packages: []laravel.Package{telegraph.New()},
		Drivers:  []db.Driver{postgres.Driver},
	}
	_ = options
}

// A Laravel handler can explicitly associate an authorized chat.
func ExampleStore_FirstOrCreateChat() {
	associate := func(ctx context.Context, token, chatID string) (telegraph.Chat, error) {
		store, err := telegraph.From(ctx).Store(ctx)
		if err != nil {
			return telegraph.Chat{}, err
		}
		bot, _, err := store.FirstOrCreateBot(ctx, token, nil)
		if err != nil {
			return telegraph.Chat{}, err
		}
		chat, _, err := store.FirstOrCreateChat(ctx, bot.ID, chatID, nil)
		return chat, err
	}
	_ = associate
}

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

func ExampleChatClient_BanChatMember() {
	ban := func(ctx context.Context, chat telegraph.ChatClient, userID int64, until int) error {
		return chat.BanChatMember(ctx, bot.BanChatMemberParams{
			UserID: userID, UntilDate: until, RevokeMessages: true,
		})
	}
	_ = ban
}

func ExampleChatClient_CreateForumTopic() {
	create := func(ctx context.Context, chat telegraph.ChatClient) (*models.ForumTopic, error) {
		return chat.CreateForumTopic(ctx, bot.CreateForumTopicParams{Name: "Support"})
	}
	_ = create
}

func ExampleClient_SetMyCommands() {
	register := func(ctx context.Context, client *telegraph.Client) error {
		return client.SetMyCommands(ctx, bot.SetMyCommandsParams{
			Commands:     []models.BotCommand{{Command: "help", Description: "Help"}},
			Scope:        &models.BotCommandScopeAllPrivateChats{},
			LanguageCode: "en",
		})
	}
	_ = register
}

func ExampleChatClient_SendPoll() {
	send := func(ctx context.Context, chat telegraph.ChatClient) (*models.Message, error) {
		anonymous := false
		return chat.SendPoll(ctx, bot.SendPollParams{
			Question:         "Which answer is correct?",
			Type:             "quiz",
			Options:          []models.InputPollOption{{Text: "A"}, {Text: "B"}},
			CorrectOptionIDs: []int{0},
			IsAnonymous:      &anonymous,
		})
	}
	_ = send
}

func ExampleClient_AnswerInlineQuery() {
	answer := func(ctx context.Context, client *telegraph.Client, queryID string) error {
		return client.AnswerInlineQuery(ctx, bot.AnswerInlineQueryParams{
			InlineQueryID: queryID,
			DisableCache:  true,
			IsPersonal:    true,
			Results: []models.InlineQueryResult{
				&models.InlineQueryResultArticle{
					ID: "example", Title: "Help",
					InputMessageContent: models.InputTextMessageContent{MessageText: "Help"},
				},
			},
		})
	}
	_ = answer
}

func ExampleChatClient_SendInvoice() {
	send := func(ctx context.Context, chat telegraph.ChatClient, orderID string) (*models.Message, error) {
		return chat.SendInvoice(ctx, bot.SendInvoiceParams{
			Title:       "Order",
			Description: "Example order",
			Payload:     orderID,
			Currency:    "XTR",
			Prices:      []models.LabeledPrice{{Label: "Item", Amount: 10}},
		})
	}
	_ = send
}

func ExampleChatClient_SendGame() {
	send := func(ctx context.Context, chat telegraph.ChatClient) (*models.Message, error) {
		return chat.SendGame(ctx, bot.SendGameParams{GameShorName: "example_game"})
	}
	_ = send
}

func ExampleChatClient_SendRichMessage() {
	send := func(ctx context.Context, chat telegraph.ChatClient) (*models.Message, error) {
		return chat.SendRichMessage(ctx, bot.SendRichMessageParams{
			RichMessage:         models.InputRichMessage{HTML: "<h1>Update</h1><p>Hello</p>"},
			DisableNotification: true,
		})
	}
	_ = send
}

func ExampleChatClient_ReadBusinessMessage() {
	read := func(ctx context.Context, chat telegraph.ChatClient, connection string, messageID int) error {
		return chat.ReadBusinessMessage(ctx, bot.ReadBusinessMessageParams{
			BusinessConnectionID: connection,
			MessageID:            messageID,
		})
	}
	_ = read
}

func ExampleClient_DeleteBusinessMessages() {
	remove := func(ctx context.Context, client *telegraph.Client, connection string, ids []int) error {
		return client.DeleteBusinessMessages(ctx, bot.DeleteBusinessMessagesParams{
			BusinessConnectionID: connection,
			MessageIDs:           ids,
		})
	}
	_ = remove
}
