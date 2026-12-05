package telegraph

import (
	"context"
	"net/http"

	"github.com/go-telegram/bot/models"
	"go.laravel.com/db"
	"go.laravel.com/notification"
)

// NotificationChannelName is stable while queued notifications are pending.
const NotificationChannelName = "telegraph"

// NotificationRoute identifies an associated chat, without credentials.
// ChatID must be a canonical nonzero signed decimal Telegram ID, not a username.
// A zero route skips delivery through Laravel's notification API.
type NotificationRoute struct {
	BotID  int64  `json:"bot_id"`
	ChatID string `json:"chat_id"`
}

// Notifiable supplies the recipient's Telegram route.
type Notifiable interface{ TelegramRoute() NotificationRoute }

// NotificationMessage is the serializable snapshot of an MVP message.
// Only plain/HTML text and the package's URL/action keyboard are supported.
type NotificationMessage struct {
	Text           string                       `json:"text"`
	HTML           bool                         `json:"html,omitempty"`
	WithoutPreview bool                         `json:"without_preview,omitempty"`
	Keyboard       *models.InlineKeyboardMarkup `json:"keyboard,omitempty"`
}

// NewNotificationMessage validates and snapshots a fluent message for delivery.
func NewNotificationMessage(m Message) (NotificationMessage, error) {
	// The queued 0.2.x snapshot cannot represent these new send options.
	// Reject them rather than silently dropping their behavior; M8 extends the channel.
	if m.hasSendOptions() || (m.mode != "" && m.mode != models.ParseModeHTML) {
		return NotificationMessage{}, invalidDelivery()
	}
	n := NotificationMessage{Text: m.text, HTML: m.mode == models.ParseModeHTML, WithoutPreview: m.withoutPreview}
	if m.hasKeyboard {
		k, err := m.keyboard.Markup()
		if err != nil {
			return NotificationMessage{}, err
		}
		n.Keyboard = k
	}
	if err := n.Validate(); err != nil {
		return NotificationMessage{}, err
	}
	return n, nil
}

// Validate checks a message before Laravel sends or queues it.
func (n NotificationMessage) Validate() error {
	_, err := n.message()
	return err
}

func (n NotificationMessage) message() (Message, error) {
	m := Text(n.Text)
	if n.HTML {
		m = HTML(n.Text)
	}
	if n.WithoutPreview {
		m = m.WithoutPreview()
	}
	if n.Keyboard != nil {
		k := NewKeyboard()
		for _, row := range n.Keyboard.InlineKeyboard {
			buttons := make([]Button, 0, len(row))
			for _, raw := range row {
				b := NewButton(raw.Text)
				if raw.URL != "" {
					b = b.URL(raw.URL)
				} else {
					cb, err := DecodeCallback(raw.CallbackData)
					if err != nil {
						return Message{}, err
					}
					b = b.Action(cb.Action)
					for _, param := range cb.Params {
						b = b.Param(param.Key, param.Value)
					}
				}
				// Reject unsupported fields rather than silently dropping them.
				built, err := b.build()
				if err != nil || built != raw {
					return Message{}, invalidDelivery()
				}
				buttons = append(buttons, b)
			}
			k = k.Row(buttons...)
		}
		m = m.Keyboard(k)
	}
	_, _, _, err := m.fields()
	if err != nil {
		return Message{}, err
	}
	return m, nil
}

// NewNotificationChannel constructs a native Laravel Go channel. Register it
// in Options.NotificationChannels or Registrar.NotificationChannels. A nil
// transport uses the default production HTTP transport. A custom transport
// must be safe for concurrent calls and is trusted application code.
func NewNotificationChannel(transport http.RoundTripper) notification.Channel {
	return notification.NewChannel(NotificationChannelName, Notifiable.TelegramRoute,
		func(ctx context.Context, route NotificationRoute, n NotificationMessage) error {
			m, err := n.message()
			if err != nil {
				return err
			}
			if route.BotID <= 0 || !validNumericChatID(route.ChatID) {
				return invalidDelivery()
			}
			if err := ctx.Err(); err != nil {
				return canceledDelivery(err, false)
			}
			store, err := NewStore(ctx, db.From(ctx))
			if err != nil {
				return err
			}
			b, err := store.FindBot(ctx, route.BotID)
			if err != nil {
				return err
			}
			chat, err := store.FindChat(ctx, b.ID, route.ChatID)
			if err != nil {
				return err
			}
			c, err := clientWithTransport(b, DefaultTimeout, transport)
			if err != nil {
				return err
			}
			defer c.CloseIdleConnections()
			_, err = c.ForChat(chat).Send(ctx, m)
			return err
		})
}
