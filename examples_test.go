package telegraph_test

import (
	"context"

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
