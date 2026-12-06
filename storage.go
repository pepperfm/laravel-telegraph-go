package telegraph

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.laravel.com/cache"
	"go.laravel.com/storage"
)

// StorageScope identifies a bot-owned namespace without storing credentials.
// Construct it with BotScope, ChatScope, UserScope or CustomScope.
type StorageScope struct {
	prefix string
}

// BotScope scopes values to a persisted internal bot ID.
func BotScope(botID int64) (StorageScope, error) {
	return newStorageScope(botID, "bot", "self")
}

// ChatScope scopes values to a persisted chat's bot and internal row ID.
func ChatScope(chat Chat) (StorageScope, error) {
	if chat.ID <= 0 {
		return StorageScope{}, ErrInvalidInput
	}
	return newStorageScope(chat.TelegraphBotID, "chat", strconv.FormatInt(chat.ID, 10))
}

// UserScope scopes a native Telegram user ID to a persisted bot.
func UserScope(botID, userID int64) (StorageScope, error) {
	if userID <= 0 {
		return StorageScope{}, ErrInvalidInput
	}
	return newStorageScope(botID, "user", strconv.FormatInt(userID, 10))
}

// CustomScope isolates an application-defined entity within its bot.
func CustomScope(botID int64, namespace, id string) (StorageScope, error) {
	ns, err := storageSegment(namespace)
	if err != nil {
		return StorageScope{}, err
	}
	return newStorageScope(botID, "custom/"+ns, id)
}

func newStorageScope(botID int64, kind, id string) (StorageScope, error) {
	if botID <= 0 {
		return StorageScope{}, ErrInvalidInput
	}
	segment, err := storageSegment(id)
	if err != nil {
		return StorageScope{}, err
	}
	return StorageScope{prefix: "telegraph/v1/" + strconv.FormatInt(botID, 10) + "/" + kind + "/" + segment + "/"}, nil
}

// Encode each logical segment independently. Lowercase hex is injective even
// on case-insensitive disks, and never introduces a path separator.
func storageSegment(value string) (string, error) {
	if len(value) == 0 || len(value) > 96 || !utf8.ValidString(value) ||
		value == "." || value == ".." || strings.ContainsAny(value, "/\\:") ||
		strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return "", ErrInvalidInput
	}
	return hex.EncodeToString([]byte(value)), nil
}

func (s StorageScope) key(key string) (string, error) {
	if s.prefix == "" {
		return "", ErrInvalidInput
	}
	segment, err := storageSegment(key)
	if err != nil {
		return "", err
	}
	return s.prefix + segment + ".json", nil
}

// MaxStorageBytes bounds the JSON value of a single scoped key.
const MaxStorageBytes = 1 << 20

// ErrStorage identifies a backend failure without exposing keys or values.
var ErrStorage = errors.New("telegraph: scoped storage operation failed")

// ErrStorageValue identifies invalid, incompatible or oversized JSON.
var ErrStorageValue = errors.New("telegraph: invalid scoped storage value")

// ScopedStorage stores typed JSON in a caller-owned Laravel cache or disk.
// Operations on distinct keys do not rewrite shared entity documents.
type ScopedStorage[T any] struct {
	scope StorageScope
	cache *cache.Cache
	disk  *storage.Disk
	ttl   time.Duration
}

// NewCacheStorage uses a Laravel cache and an explicit positive TTL. Laravel
// treats nonpositive TTL as deletion; use file storage for durable values.
func NewCacheStorage[T any](scope StorageScope, backend *cache.Cache, ttl time.Duration) (*ScopedStorage[T], error) {
	if scope.prefix == "" || backend == nil || ttl <= 0 {
		return nil, ErrInvalidInput
	}
	return &ScopedStorage[T]{scope: scope, cache: backend, ttl: ttl}, nil
}

// NewFileStorage uses a caller-owned Laravel disk without expiration.
func NewFileStorage[T any](scope StorageScope, disk *storage.Disk) (*ScopedStorage[T], error) {
	if scope.prefix == "" || disk == nil {
		return nil, ErrInvalidInput
	}
	return &ScopedStorage[T]{scope: scope, disk: disk}, nil
}

func (s *ScopedStorage[T]) key(ctx context.Context, key string) (string, error) {
	if ctx == nil || s == nil || (s.cache == nil && s.disk == nil) {
		return "", ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	path, err := s.scope.key(key)
	if err != nil {
		return "", err
	}
	if s.cache != nil {
		// Native database caches use varchar(255) keys. Hash the entire
		// unambiguous logical path, not its individual components.
		digest := sha256.Sum256([]byte(path))
		return "telegraph/v1/" + hex.EncodeToString(digest[:]), nil
	}
	return path, nil
}

func storageFailure(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, storage.ErrTooLarge):
		return ErrStorageValue
	default:
		return ErrStorage
	}
}

// Native cache.Get validates JSON before returning RawMessage. Preserve the
// distinction between malformed values and backend failures across both stores.
func cacheReadFailure(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var syntax *stdjson.SyntaxError
	var mismatch *stdjson.UnmarshalTypeError
	var syntactic *jsontext.SyntacticError
	var semantic *json.SemanticError
	if errors.As(err, &syntax) || errors.As(err, &mismatch) ||
		errors.As(err, &syntactic) || errors.As(err, &semantic) {
		return ErrStorageValue
	}
	return storageFailure(ctx, err)
}

// Set replaces one key with typed JSON. A cache write refreshes its TTL.
func (s *ScopedStorage[T]) Set(ctx context.Context, key string, value T) error {
	path, err := s.key(ctx, key)
	if err != nil {
		return err
	}
	// Match the native cache encoder so escaping cannot expand an accepted
	// value beyond the same limit on one backend.
	raw, err := json.Marshal(value, jsontext.EscapeForHTML(true), jsontext.EscapeForJS(true))
	if err != nil || len(raw) > MaxStorageBytes {
		return ErrStorageValue
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.cache != nil {
		return storageFailure(ctx, s.cache.Put(ctx, path, stdjson.RawMessage(raw), s.ttl))
	}
	return storageFailure(ctx, s.disk.Put(ctx, path, raw))
}

// Get distinguishes missing or expired values from present zero/null values.
// Use a pointer type for nullable values. Backend failures are not misses.
func (s *ScopedStorage[T]) Get(ctx context.Context, key string) (T, bool, error) {
	var zero T
	path, err := s.key(ctx, key)
	if err != nil {
		return zero, false, err
	}
	var raw []byte
	if s.cache != nil {
		var found bool
		raw, found, err = s.cache.Get[stdjson.RawMessage](ctx, path)
		if err != nil {
			return zero, false, cacheReadFailure(ctx, err)
		}
		if !found {
			return zero, false, ctx.Err()
		}
	} else {
		raw, err = s.disk.GetWithLimit(ctx, path, MaxStorageBytes)
		if errors.Is(err, fs.ErrNotExist) {
			return zero, false, ctx.Err()
		}
		if err != nil {
			return zero, false, storageFailure(ctx, err)
		}
	}
	if err := ctx.Err(); err != nil {
		return zero, false, err
	}
	var value T
	if len(raw) > MaxStorageBytes || json.Unmarshal(raw, &value) != nil {
		return zero, false, ErrStorageValue
	}
	return value, true, nil
}

// Forget removes only the requested key; forgetting a missing key succeeds.
func (s *ScopedStorage[T]) Forget(ctx context.Context, key string) error {
	path, err := s.key(ctx, key)
	if err != nil {
		return err
	}
	if s.cache != nil {
		return storageFailure(ctx, s.cache.Forget(ctx, path))
	}
	return storageFailure(ctx, s.disk.Delete(ctx, path))
}
