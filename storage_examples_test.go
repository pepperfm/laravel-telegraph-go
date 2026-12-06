package telegraph_test

import (
	"context"
	"time"

	telegraph "github.com/pepperfm/laravel-telegraph-go"
	"go.laravel.com/cache"
	"go.laravel.com/storage"
)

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
