//go:build integration

package telegraph

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

func TestPostgresPersistenceParity(t *testing.T) {
	ctx, conn := postgresFixture(t)
	runMigrations(t, ctx, conn)
	s := fixtureStore(t, ctx, conn)
	a := fixtureBot(t, ctx, s, "fixture-persistence-a")
	b := fixtureBot(t, ctx, s, "fixture-persistence-b")
	name := "fixture"
	c, created, err := s.FirstOrCreateChat(ctx, a.ID, "-9007199254740993", &name)
	if err != nil || !created {
		t.Fatal("chat create", err)
	}
	d, created, err := s.FirstOrCreateChat(ctx, b.ID, c.ChatID, nil)
	if err != nil || !created || d.ID == c.ID {
		t.Fatal("chat isolation", err)
	}
	e, _, err := s.FirstOrCreateChat(ctx, a.ID, "9007199254740997", nil)
	if err != nil {
		t.Fatal(err)
	}
	found, err := s.FindChatByID(ctx, a.ID, c.ID)
	if err != nil || found.ChatID != c.ChatID || found.Name == nil || *found.Name != name {
		t.Fatal("internal lookup", err)
	}
	if _, err := s.FindChatByID(ctx, b.ID, c.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("foreign chat accepted")
	}
	if _, err := s.FindChatByID(ctx, a.ID, 999999); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("missing chat")
	}
	chats, err := s.ListChats(ctx, a.ID)
	if err != nil || len(chats) != 2 || chats[0].ID != c.ID || chats[1].ID != e.ID {
		t.Fatal("scoped chat list", err)
	}
	chats, err = s.ListChats(ctx, b.ID)
	if err != nil || len(chats) != 1 || chats[0].ID != d.ID {
		t.Fatal("foreign chat list", err)
	}
	chats, err = s.ListChats(ctx, 999999)
	if err != nil || chats == nil || len(chats) != 0 {
		t.Fatal("empty list", err)
	}
	if _, err := s.ListChats(ctx, 0); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid bot")
	}
	if _, err := s.FindChatByID(ctx, a.ID, 0); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid chat")
	}

	loaded, err := model.Query[Bot]().With("chats").Where("id", "=", a.ID).First(ctx)
	if err != nil || len(loaded.Chats) != 2 {
		t.Fatal("native bot relation", err)
	}
	for _, chat := range loaded.Chats {
		if chat.TelegraphBotID != a.ID {
			t.Fatal("relation isolation")
		}
	}
	rollback := errors.New("fixture rollback")
	err = db.Transaction(ctx, func(tx context.Context) error {
		transient, _, err := s.FirstOrCreateChat(tx, a.ID, "999", nil)
		if err != nil {
			return err
		}
		if _, err = s.FindChatByID(tx, a.ID, transient.ID); err != nil {
			return err
		}
		chats, err := s.ListChats(tx, a.ID)
		if err != nil || len(chats) != 3 {
			return errors.New("list escaped active transaction")
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal("rollback", err)
	}
	chats, err = s.ListChats(ctx, a.ID)
	if err != nil || len(chats) != 2 {
		t.Fatal("rollback escaped", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.ListChats(canceled, a.ID); !errors.Is(err, context.Canceled) {
		t.Fatal("list cancellation")
	}
	if _, err := s.FindChatByID(canceled, a.ID, c.ID); !errors.Is(err, context.Canceled) {
		t.Fatal("lookup cancellation")
	}
}

func registerPersistenceParity(t *testing.T) {
	t.Run("bot-chat-persistence", func(t *testing.T) {
		t.Run("fresh schema and native relations", TestPostgresFresh)
		t.Run("scoped lookup and transaction", TestPostgresPersistenceParity)
		t.Run("schema adoption", TestPostgresAdoption)
		t.Run("concurrent create", TestPostgresConcurrentCreate)
		t.Run("rollback", TestPostgresTransactionRollback)
		t.Run("writer context", TestPostgresWriterReads)
		t.Run("credential-free route and association", TestPostgresWebhook)
	})
}
