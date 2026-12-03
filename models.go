package telegraph

import (
	"time"
)

// Bot represents a stored Telegram bot. Token is excluded from JSON and
// formatted diagnostics; treat direct access to it as credential access.
type Bot struct {
	ID        int64      `json:"id"`
	Token     string     `db:"token" json:"-"`
	Name      *string    `json:"name"`
	CreatedAt *time.Time `json:"created_at"`
	UpdatedAt *time.Time `json:"updated_at"`
	Chats     []Chat     `model:"has_many,foreign_key=telegraph_bot_id" json:"-"`
}

// TableName returns the compatible Telegraph table.
func (Bot) TableName() string { return "telegraph_bots" }

// String deliberately omits all credentials and model fields.
func (Bot) String() string { return "telegraph.Bot{redacted}" }

// GoString redacts credentials in Go-syntax formatting.
func (b Bot) GoString() string { return b.String() }

// Chat represents a Telegram chat associated with a stored bot.
type Chat struct {
	ID             int64      `json:"id"`
	ChatID         string     `json:"chat_id"`
	Name           *string    `json:"name"`
	TelegraphBotID int64      `json:"telegraph_bot_id"`
	CreatedAt      *time.Time `json:"created_at"`
	UpdatedAt      *time.Time `json:"updated_at"`
	Bot            *Bot       `model:"belongs_to,foreign_key=telegraph_bot_id" json:"-"`
}

// TableName returns the compatible Telegraph table.
func (Chat) TableName() string { return "telegraph_chats" }
