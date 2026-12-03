package telegraph

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"unicode"

	"github.com/go-telegram/bot/models"
)

// ErrWebhookRejected marks an explicit authorization denial by a consumer.
var ErrWebhookRejected = errors.New("telegraph: webhook rejected")

// UpdateHandler is called synchronously with a request-scoped context.
type UpdateHandler func(context.Context, UpdateContext) error

// Registration describes one explicit command or action registration.
type Registration struct {
	kind, name string
	handle     UpdateHandler
}

// Command registers a slash command without its slash or username suffix.
func Command(name string, h UpdateHandler) Registration { return Registration{"command", name, h} }

// Action registers an exact callback action name.
func Action(name string, h UpdateHandler) Registration { return Registration{"action", name, h} }

var commandPattern = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)
var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,32}$`)

func validRegistration(r Registration) bool {
	if r.handle == nil {
		return false
	}
	switch r.kind {
	case "command":
		return commandPattern.MatchString(r.name)
	case "action":
		_, err := EncodeCallback(r.name)
		return err == nil && r.name == legacyTrim(r.name)
	default:
		return false
	}
}

func parseCommand(text, username string, entities []models.MessageEntity) (string, string, bool) {
	if !strings.HasPrefix(text, "/") {
		return "", "", false
	}
	head, parameter := text[1:], ""
	if i := strings.IndexFunc(head, unicode.IsSpace); i >= 0 {
		parameter = strings.TrimSpace(head[i:])
		head = head[:i]
	}
	name, address, addressed := strings.Cut(head, "@")
	if !commandPattern.MatchString(name) {
		return "", "", false
	}
	if addressed && (!usernamePattern.MatchString(address) || username == "" || !strings.EqualFold(username, address)) {
		return "", "", false
	}
	// The validated command token is ASCII: its byte length is also
	// its UTF-16 length, including the leading slash and username.
	for _, entity := range entities {
		if entity.Type == models.MessageEntityTypeBotCommand && entity.Offset == 0 && entity.Length == len(head)+1 {
			return name, parameter, true
		}
	}
	return "", "", false
}

func (w *Webhook) selectHandler(u *models.Update) (UpdateContext, UpdateHandler, error) {
	event := UpdateContext{Update: u}
	if m := u.Message; m != nil {
		event.Message, event.From, event.Chat = m, m.From, &m.Chat
		name, param, ok := parseCommand(m.Text, w.username, m.Entities)
		if !ok {
			return event, nil, nil
		}
		event.Command, event.Parameter = name, param
		return event, w.commands[name], nil
	}
	if q := u.CallbackQuery; q != nil {
		event.From = &q.From
		event.Message = q.Message.Message
		event.InaccessibleMessage = q.Message.InaccessibleMessage
		if event.Message != nil {
			event.Chat = &event.Message.Chat
		}
		if event.InaccessibleMessage != nil {
			event.Chat = &event.InaccessibleMessage.Chat
		}
		if q.GameShortName != "" {
			return event, nil, nil
		}
		cb, err := DecodeCallback(q.Data)
		if err != nil {
			return UpdateContext{}, nil, ErrInvalidInput
		}
		event.Callback = &cb
		return event, w.actions[cb.Action], nil
	}
	return event, nil, nil
}
