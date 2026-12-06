package telegraph

import (
	"encoding/hex"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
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
