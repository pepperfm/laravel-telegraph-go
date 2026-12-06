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

// NotificationMessage is a credential-free, serializable text message snapshot.
// HTML and WithoutPreview retain the original queued JSON contract.
type NotificationMessage struct {
	Text           string                       `json:"text"`
	HTML           bool                         `json:"html,omitempty"`
	WithoutPreview bool                         `json:"without_preview,omitempty"`
	Keyboard       *models.InlineKeyboardMarkup `json:"keyboard,omitempty"`
	ParseMode      models.ParseMode             `json:"parse_mode,omitzero"`
	Silent         bool                         `json:"silent,omitzero"`
	ProtectContent bool                         `json:"protect_content,omitzero"`
	ReplyTo        int                          `json:"reply_to,omitzero"`
	ThreadID       int                          `json:"thread_id,omitzero"`
	// Nonzero BotID and nonempty ChatID override the corresponding route fields.
	BotID  int64  `json:"bot_id,omitzero"`
	ChatID string `json:"chat_id,omitzero"`
}

// NewNotificationMessage validates and snapshots a fluent message for delivery.
func NewNotificationMessage(m Message) (NotificationMessage, error) {
	if _, _, _, err := m.fields(); err != nil {
		return NotificationMessage{}, err
	}
	n := NotificationMessage{
		Text: m.text, HTML: m.mode == models.ParseModeHTML,
		WithoutPreview: m.withoutPreview, Silent: m.silent,
		ProtectContent: m.protectContent, ReplyTo: m.replyID, ThreadID: m.threadID,
	}
	if !n.HTML {
		n.ParseMode = m.mode
	}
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
	return n.buildMessage(false)
}

// Media captions may be omitted, while text sends require content.
func (n NotificationMessage) buildMessage(allowEmpty bool) (Message, error) {
	if n.BotID < 0 || (n.ChatID != "" && !validNumericChatID(n.ChatID)) ||
		n.ReplyTo < 0 || n.ThreadID < 0 || (n.HTML && n.ParseMode != "" && n.ParseMode != models.ParseModeHTML) {
		return Message{}, invalidDelivery()
	}
	mode := n.ParseMode
	if n.HTML {
		mode = models.ParseModeHTML
	}
	var m Message
	switch mode {
	case "":
		m = Text(n.Text)
	case models.ParseModeHTML:
		m = HTML(n.Text)
	case models.ParseModeMarkdownV1:
		m = Markdown(n.Text)
	case models.ParseModeMarkdown:
		m = MarkdownV2(n.Text)
	default:
		return Message{}, invalidDelivery()
	}
	if n.Silent {
		m = m.Silent()
	}
	if n.ProtectContent {
		m = m.ProtectContent()
	}
	if n.ReplyTo != 0 {
		m = m.ReplyTo(n.ReplyTo)
	}
	if n.ThreadID != 0 {
		m = m.InThread(n.ThreadID)
	}
	if n.WithoutPreview {
		m = m.WithoutPreview()
	}
	if n.Keyboard != nil {
		if n.Keyboard.ForceReply || n.Keyboard.InlineKeyboard == nil {
			return Message{}, invalidDelivery()
		}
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
	// Validate the existing builder, including markup, even for an empty
	// media caption; never put the placeholder on the wire.
	check := m
	if allowEmpty && check.text == "" {
		check.text = " "
	}
	if _, _, _, err := check.fields(); err != nil {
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
			if err := deliverNotification(ctx, route, n, transport); err != nil {
				return terminalQueueFailure(ctx, err)
			}
			return nil
		})
}

func (n NotificationMessage) target(route NotificationRoute) (NotificationRoute, error) {
	if n.BotID != 0 {
		route.BotID = n.BotID
	}
	if n.ChatID != "" {
		route.ChatID = n.ChatID
	}
	if route.BotID <= 0 || !validNumericChatID(route.ChatID) {
		return NotificationRoute{}, invalidDelivery()
	}
	return route, nil
}

func deliverNotification(ctx context.Context, route NotificationRoute, n NotificationMessage, transport http.RoundTripper) error {
	m, err := n.message()
	if err != nil {
		return err
	}
	route, err = n.target(route)
	if err != nil {
		return err
	}
	return deliverToStoredChat(ctx, route, transport, func(ctx context.Context, target ChatClient) error {
		_, err := target.Send(ctx, m)
		return err
	})
}

func deliverToStoredChat(ctx context.Context, route NotificationRoute, transport http.RoundTripper, send func(context.Context, ChatClient) error) error {
	if ctx == nil || route.BotID <= 0 || !validNumericChatID(route.ChatID) {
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
	return send(ctx, c.ForChat(chat))
}
