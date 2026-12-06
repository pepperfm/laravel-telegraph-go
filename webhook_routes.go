package telegraph

import (
	"context"
	"slices"
	"sync"

	"github.com/go-telegram/bot/models"
)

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
