package telegraph

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// UpdateContext contains SDK models for the incoming event and its persisted
// bot. StoredChat is nil for an unknown or inline-only chat. A missing sender
// or inaccessible callback message is represented explicitly, not fabricated.
type UpdateContext struct {
	Update              *models.Update
	Bot                 Bot
	Message             *models.Message
	InaccessibleMessage *models.InaccessibleMessage
	From                *models.User
	Chat                *models.Chat
	StoredChat          *Chat
	Command             string
	Parameter           string
	Callback            *Callback
	Client              *Client
	store               webhookStore
}

// AssociateChat explicitly associates the event's chat with its bot.
// Call only after application-specific authorization.
func (e UpdateContext) AssociateChat(ctx context.Context, name *string) (Chat, bool, error) {
	if e.store == nil || e.Chat == nil || e.Chat.ID == 0 || e.Bot.ID <= 0 {
		return Chat{}, false, ErrInvalidInput
	}
	return e.store.FirstOrCreateChat(ctx, e.Bot.ID, strconv.FormatInt(e.Chat.ID, 10), name)
}

// Reply sends a new message to the event's chat. Inline-only events cannot reply.
func (e UpdateContext) Reply(ctx context.Context, m Message) (*models.Message, error) {
	if e.Chat == nil || e.Client == nil {
		return nil, invalidDelivery()
	}
	return e.Client.Chat(strconv.FormatInt(e.Chat.ID, 10)).Send(ctx, m)
}

// EditText edits the accessible message or inline message for a callback.
func (e UpdateContext) EditText(ctx context.Context, m Message) (EditResult, error) {
	if e.Client == nil || e.Update == nil || e.Update.CallbackQuery == nil {
		return EditResult{}, invalidDelivery()
	}
	if q := e.Update.CallbackQuery; q.InlineMessageID != "" {
		return e.Client.EditInlineText(ctx, q.InlineMessageID, m)
	}
	if e.Message == nil || e.Chat == nil {
		return EditResult{}, invalidDelivery()
	}
	return e.Client.Chat(strconv.FormatInt(e.Chat.ID, 10)).EditText(ctx, e.Message.ID, m)
}

// ReplaceKeyboard replaces or clears the callback's accessible or inline keyboard.
func (e UpdateContext) ReplaceKeyboard(ctx context.Context, k Keyboard) (EditResult, error) {
	if e.Client == nil || e.Update == nil || e.Update.CallbackQuery == nil {
		return EditResult{}, invalidDelivery()
	}
	if q := e.Update.CallbackQuery; q.InlineMessageID != "" {
		return e.Client.ReplaceInlineKeyboard(ctx, q.InlineMessageID, k)
	}
	if e.Message == nil || e.Chat == nil {
		return EditResult{}, invalidDelivery()
	}
	return e.Client.Chat(strconv.FormatInt(e.Chat.ID, 10)).ReplaceKeyboard(ctx, e.Message.ID, k)
}

// Answer acknowledges the callback with optional text and alert.
func (e UpdateContext) Answer(ctx context.Context, text string, alert bool) error {
	if e.Client == nil || e.Update == nil || e.Update.CallbackQuery == nil {
		return invalidDelivery()
	}
	return e.Client.AnswerCallback(ctx, bot.AnswerCallbackQueryParams{CallbackQueryID: e.Update.CallbackQuery.ID, Text: text, ShowAlert: alert})
}

// UpdateMatch selects a typed update. A match must be quick, concurrency-safe
// and read-only. It runs after ingress authentication and before chat policy.
type UpdateMatch func(*models.Update) bool

// UpdateMiddleware wraps an authorized update handler. It can short-circuit
// or propagate an error through the same HTTP status mapping as the handler.
// Invoke next synchronously at most once; do not retain the event or next.
type UpdateMiddleware func(context.Context, UpdateContext, UpdateHandler) error

type updateRoute struct {
	name   string
	match  UpdateMatch
	handle UpdateHandler
}

type updateRoutes struct {
	mu     sync.RWMutex
	routes []updateRoute
}

// RegisterUpdate adds a named typed route. Routes are tested in registration
// order after registered legacy commands/actions, and only the first match runs.
func (w *Webhook) RegisterUpdate(name string, match UpdateMatch, handle UpdateHandler) error {
	if w == nil || w.typed == nil || !commandPattern.MatchString(name) || match == nil || handle == nil {
		return ErrInvalidInput
	}
	registry := w.typed
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if routeIndex(registry.routes, name) >= 0 {
		return ErrInvalidInput
	}
	registry.routes = append(slices.Clone(registry.routes), updateRoute{name, match, handle})
	return nil
}

// UnregisterUpdate removes a named typed route. A dispatch that already took
// a routing snapshot may still use the removed route.
func (w *Webhook) UnregisterUpdate(name string) bool {
	if w == nil || w.typed == nil {
		return false
	}
	registry := w.typed
	registry.mu.Lock()
	defer registry.mu.Unlock()
	index := routeIndex(registry.routes, name)
	if index < 0 {
		return false
	}
	registry.routes = slices.Delete(slices.Clone(registry.routes), index, index+1)
	return true
}

func routeIndex(routes []updateRoute, name string) int {
	return slices.IndexFunc(routes, func(route updateRoute) bool { return route.name == name })
}

func (r *updateRoutes) snapshot() []updateRoute {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.routes
}

func matchTyped(event *UpdateContext, routes []updateRoute) (UpdateHandler, error) {
	if len(routes) == 0 {
		return nil, nil
	}
	setTypedContext(event)
	if !validTypedContext(event) {
		return nil, ErrInvalidInput
	}
	for _, route := range routes {
		if route.match(event.Update) {
			return route.handle, nil
		}
	}
	return nil, nil
}

// Project the chat/sender of native events used for chat lookup and policy.
func setTypedContext(event *UpdateContext) {
	u := event.Update
	if event.Chat == nil {
		event.Chat = u.EffectiveChat()
	}
	if event.From == nil {
		event.From = u.EffectiveUser()
	}
	switch {
	case u.Message != nil:
		event.Message = u.Message
	case u.EditedMessage != nil:
		event.Message = u.EditedMessage
	case u.ChannelPost != nil:
		event.Message = u.ChannelPost
	case u.EditedChannelPost != nil:
		event.Message = u.EditedChannelPost
	case u.BusinessMessage != nil:
		event.Message = u.BusinessMessage
	case u.EditedBusinessMessage != nil:
		event.Message = u.EditedBusinessMessage
	case u.GuestMessage != nil:
		event.Message = u.GuestMessage
	}
}

// Validate the identities required by policy and the supported event shapes.
// Do not duplicate every optional field of the native Telegram models.
func validTypedContext(e *UpdateContext) bool {
	if (e.Chat != nil && !validWebhookChat(*e.Chat)) ||
		(e.From != nil && (e.From.ID <= 0 || e.From.FirstName == "")) ||
		(e.Message != nil && (e.Message.ID <= 0 || e.Message.Date <= 0)) {
		return false
	}
	u := e.Update
	switch {
	case u.InlineQuery != nil:
		return validMessageText(u.InlineQuery.ID) && e.From != nil
	case u.PreCheckoutQuery != nil:
		q := u.PreCheckoutQuery
		return validMessageText(q.ID) && e.From != nil && validMessageText(q.InvoicePayload) && validMessageText(q.Currency) && q.TotalAmount >= 0
	case u.MessageReaction != nil:
		r := u.MessageReaction
		return r.MessageID > 0 && r.Date > 0 && (r.User != nil) != (r.ActorChat != nil) &&
			(r.ActorChat == nil || validWebhookChat(*r.ActorChat)) &&
			validIncomingReactions(r.OldReaction) && validIncomingReactions(r.NewReaction)
	case u.MessageReactionCount != nil:
		return validIncomingReactionCounts(u.MessageReactionCount)
	case u.BusinessConnection != nil:
		b := u.BusinessConnection
		return validMessageText(b.ID) && e.From != nil && b.UserChatID > 0 && b.Date > 0
	case u.DeletedBusinessMessages != nil:
		b := u.DeletedBusinessMessages
		if !validMessageText(b.BusinessConnectionID) || len(b.MessageIDs) == 0 {
			return false
		}
		for _, id := range b.MessageIDs {
			if id <= 0 {
				return false
			}
		}
		return true
	case u.Poll != nil:
		return validPollContent(u.Poll)
	case u.PollAnswer != nil:
		a := u.PollAnswer
		return validMessageText(a.PollID) && (a.User != nil) != (a.VoterChat != nil) &&
			(a.VoterChat == nil || validWebhookChat(*a.VoterChat)) && validPollAnswerOptions(a)
	case u.ChatJoinRequest != nil:
		return e.From != nil && u.ChatJoinRequest.Date > 0 && u.ChatJoinRequest.UserChatID > 0
	case u.MyChatMember != nil:
		return validTypedMembership(u.MyChatMember)
	case u.ChatMember != nil:
		return validTypedMembership(u.ChatMember)
	default:
		return true
	}
}

func validTypedMembership(update *models.ChatMemberUpdated) bool {
	old, next := memberUser(&update.OldChatMember), memberUser(&update.NewChatMember)
	return update.Date > 0 && old != nil && next != nil && old.ID > 0 && old.ID == next.ID
}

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
