package telegraph

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// ErrPersistence identifies a database failure without exposing driver details.
var ErrPersistence = errors.New("telegraph: database operation failed")

// ErrInvalidInput identifies invalid package arguments.
var ErrInvalidInput = errors.New("telegraph: invalid persistence input")

// Store uses the caller's Laravel connection, including its active transaction.
type Store struct{ conn *db.DB }

// NewStore validates the existing schema before exposing persistence operations.
func NewStore(ctx context.Context, conn *db.DB) (*Store, error) {
	if ctx == nil || conn == nil {
		return nil, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := ValidateSchema(conn.Within(ctx).Writer().Context(ctx)); err != nil {
		return nil, err
	}
	return &Store{conn: conn}, nil
}

func (s *Store) context(ctx context.Context) (context.Context, error) {
	if ctx == nil || s == nil || s.conn == nil {
		return nil, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.conn.Within(ctx).Writer().Context(ctx), nil
}

func safeDBError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case db.IsNotFound(err):
		return sql.ErrNoRows
	default:
		return ErrPersistence
	}
}

func validText(v string) bool {
	return v != "" && utf8.ValidString(v) && utf8.RuneCountInString(v) <= 255 && !strings.ContainsRune(v, 0)
}
func validName(v *string) bool {
	return v == nil || *v == "" || validText(*v)
}

// FindBot retrieves a bot by its internal ID.
func (s *Store) FindBot(ctx context.Context, id int64) (Bot, error) {
	ctx, err := s.context(ctx)
	if err != nil {
		return Bot{}, err
	}
	if id <= 0 {
		return Bot{}, ErrInvalidInput
	}
	b, err := model.Find[Bot](ctx, id)
	return b, safeDBError(err)
}

// FindBotByToken retrieves a bot by its exact stored token.
func (s *Store) FindBotByToken(ctx context.Context, token string) (Bot, error) {
	ctx, err := s.context(ctx)
	if err != nil {
		return Bot{}, err
	}
	if !validText(token) {
		return Bot{}, ErrInvalidInput
	}
	b, err := model.Query[Bot]().Where("token", "=", token).First(ctx)
	if err != nil {
		return Bot{}, safeDBError(err)
	}
	if subtle.ConstantTimeCompare([]byte(b.Token), []byte(token)) != 1 {
		return Bot{}, sql.ErrNoRows
	}
	return b, nil
}

// FirstOrCreateBot finds or creates a bot without changing an existing row.
func (s *Store) FirstOrCreateBot(ctx context.Context, token string, name *string) (Bot, bool, error) {
	ctx, err := s.context(ctx)
	if err != nil {
		return Bot{}, false, err
	}
	if !validText(token) || !validName(name) {
		return Bot{}, false, ErrInvalidInput
	}
	b, created, err := model.FirstOrCreate[Bot](ctx, db.Values{"token": token}, db.Values{"name": name})
	if err != nil {
		return Bot{}, false, safeDBError(err)
	}
	if subtle.ConstantTimeCompare([]byte(b.Token), []byte(token)) != 1 {
		return Bot{}, false, ErrSchema
	}
	return b, created, nil
}

// FindChat retrieves a chat scoped to its stored bot.
func (s *Store) FindChat(ctx context.Context, botID int64, chatID string) (Chat, error) {
	ctx, err := s.context(ctx)
	if err != nil {
		return Chat{}, err
	}
	if botID <= 0 || !validText(chatID) {
		return Chat{}, ErrInvalidInput
	}
	c, err := model.Query[Chat]().Where("telegraph_bot_id", "=", botID).Where("chat_id", "=", chatID).First(ctx)
	if err != nil {
		return Chat{}, safeDBError(err)
	}
	if c.TelegraphBotID != botID || c.ChatID != chatID {
		return Chat{}, sql.ErrNoRows
	}
	return c, nil
}

// FirstOrCreateChat explicitly associates a chat with a bot.
func (s *Store) FirstOrCreateChat(ctx context.Context, botID int64, chatID string, name *string) (Chat, bool, error) {
	ctx, err := s.context(ctx)
	if err != nil {
		return Chat{}, false, err
	}
	if botID <= 0 || !validText(chatID) || !validName(name) {
		return Chat{}, false, ErrInvalidInput
	}
	c, created, err := model.FirstOrCreate[Chat](ctx, db.Values{"telegraph_bot_id": botID, "chat_id": chatID}, db.Values{"name": name})
	if err != nil {
		return Chat{}, false, safeDBError(err)
	}
	if c.TelegraphBotID != botID || c.ChatID != chatID {
		return Chat{}, false, ErrSchema
	}
	return c, created, nil
}

// FindChatByID retrieves a persisted chat by internal row ID within its bot.
// A row belonging to another bot is indistinguishable from a missing row.
func (s *Store) FindChatByID(ctx context.Context, botID, id int64) (Chat, error) {
	ctx, err := s.context(ctx)
	if err != nil {
		return Chat{}, err
	}
	if botID <= 0 || id <= 0 {
		return Chat{}, ErrInvalidInput
	}
	chat, err := model.Query[Chat]().Where("telegraph_bot_id", "=", botID).Where("id", "=", id).First(ctx)
	if err != nil {
		return Chat{}, safeDBError(err)
	}
	if chat.TelegraphBotID != botID || chat.ID != id {
		return Chat{}, sql.ErrNoRows
	}
	return chat, nil
}

// ListChats returns a bot's associated chats ordered by internal row ID.
// An empty scope returns an empty slice without creating any records.
func (s *Store) ListChats(ctx context.Context, botID int64) ([]Chat, error) {
	ctx, err := s.context(ctx)
	if err != nil {
		return nil, err
	}
	if botID <= 0 {
		return nil, ErrInvalidInput
	}
	chats, err := model.Query[Chat]().Where("telegraph_bot_id", "=", botID).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, safeDBError(err)
	}
	for _, chat := range chats {
		if chat.TelegraphBotID != botID || chat.ID <= 0 {
			return nil, ErrSchema
		}
	}
	return chats, nil
}
