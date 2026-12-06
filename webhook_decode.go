package telegraph

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/go-telegram/bot/models"
)

// Keep a single exact discriminator and the stricter legacy validators.
// All other known members are decoded by the pinned SDK model.
func decodeWebhookUpdate(body []byte, typed bool) (*models.Update, error) {
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(body, &fields); err != nil || len(fields) != 2 {
		return nil, ErrInvalidInput
	}
	u := &models.Update{}
	if err := json.Unmarshal(fields["update_id"], &u.ID); err != nil || u.ID <= 0 {
		return nil, ErrInvalidInput
	}
	for name, raw := range fields {
		if name == "update_id" {
			continue
		}
		if name == "" || raw.Kind() != '{' {
			return nil, ErrInvalidInput
		}
		switch name {
		case "message", "edited_message", "channel_post", "edited_channel_post", "business_message", "edited_business_message", "guest_message":
			if name != "message" && !typed {
				return nil, nil
			}
			msg, inaccessible, err := decodeWebhookMessage(raw)
			if err != nil || inaccessible != nil {
				return nil, ErrInvalidInput
			}
			switch name {
			case "message":
				u.Message = msg
			case "edited_message":
				u.EditedMessage = msg
			case "channel_post":
				u.ChannelPost = msg
			case "edited_channel_post":
				u.EditedChannelPost = msg
			case "business_message", "edited_business_message":
				if !validMessageText(msg.BusinessConnectionID) {
					return nil, ErrInvalidInput
				}
				if name == "business_message" {
					u.BusinessMessage = msg
				} else {
					u.EditedBusinessMessage = msg
				}
			case "guest_message":
				u.GuestMessage = msg
			}
		case "callback_query":
			q, err := decodeWebhookCallback(raw)
			if err != nil {
				return nil, err
			}
			u.CallbackQuery = q
		default:
			if !typed {
				return nil, nil
			}
			if !validTypedWire(name, raw) {
				return nil, ErrInvalidInput
			}
			var decoded struct {
				models.Update
				Unknown jsontext.Value `json:",unknown"`
			}
			if err := json.Unmarshal(body, &decoded); err != nil {
				return nil, ErrInvalidInput
			}
			if len(decoded.Unknown) != 0 {
				return nil, nil
			}
			u = &decoded.Update
		}
	}
	return u, nil
}

type messageFields struct {
	Date              *int           `json:"date"`
	From              jsontext.Value `json:"from"`
	SuccessfulPayment jsontext.Value `json:"successful_payment"`
	Poll              jsontext.Value `json:"poll"`
}

func validWebhookChat(chat models.Chat) bool {
	if chat.ID == 0 {
		return false
	}
	switch chat.Type {
	case models.ChatTypePrivate, models.ChatTypeGroup, models.ChatTypeSupergroup, models.ChatTypeChannel:
		return true
	default:
		return false
	}
}

func decodeWebhookUser(raw jsontext.Value) (*models.User, error) {
	if raw.Kind() != '{' {
		return nil, ErrInvalidInput
	}
	var fields struct {
		IsBot *bool `json:"is_bot"`
	}
	if err := json.Unmarshal(raw, &fields, json.MatchCaseInsensitiveNames(true)); err != nil || fields.IsBot == nil {
		return nil, ErrInvalidInput
	}
	var user models.User
	if err := json.Unmarshal(raw, &user, json.MatchCaseInsensitiveNames(true)); err != nil || user.ID <= 0 || user.FirstName == "" {
		return nil, ErrInvalidInput
	}
	return &user, nil
}

func decodeWebhookMessage(raw jsontext.Value) (*models.Message, *models.InaccessibleMessage, error) {
	if raw.Kind() != '{' {
		return nil, nil, ErrInvalidInput
	}
	var fields messageFields
	if err := json.Unmarshal(raw, &fields, json.MatchCaseInsensitiveNames(true)); err != nil || fields.Date == nil || *fields.Date < 0 {
		return nil, nil, ErrInvalidInput
	}
	if *fields.Date == 0 {
		var msg models.InaccessibleMessage
		if err := json.Unmarshal(raw, &msg, json.MatchCaseInsensitiveNames(true)); err != nil || msg.MessageID <= 0 || !validWebhookChat(msg.Chat) {
			return nil, nil, ErrInvalidInput
		}
		return nil, &msg, nil
	}
	var msg models.Message
	if err := json.Unmarshal(raw, &msg, json.MatchCaseInsensitiveNames(true)); err != nil || msg.ID <= 0 || !validWebhookChat(msg.Chat) {
		return nil, nil, ErrInvalidInput
	}
	if len(fields.From) != 0 {
		user, err := decodeWebhookUser(fields.From)
		if err != nil {
			return nil, nil, err
		}
		msg.From = user
	}
	if len(fields.SuccessfulPayment) != 0 && !validWirePayment(fields.SuccessfulPayment) {
		return nil, nil, ErrInvalidInput
	}
	if len(fields.Poll) != 0 && (!validWirePoll(fields.Poll) || !validPollContent(msg.Poll)) {
		return nil, nil, ErrInvalidInput
	}
	return &msg, nil, nil
}

func decodeWebhookCallback(raw jsontext.Value) (*models.CallbackQuery, error) {
	var fields struct {
		Message jsontext.Value `json:"message"`
		From    jsontext.Value `json:"from"`
	}
	if err := json.Unmarshal(raw, &fields, json.MatchCaseInsensitiveNames(true)); err != nil {
		return nil, ErrInvalidInput
	}
	var q models.CallbackQuery
	if err := json.Unmarshal(raw, &q, json.MatchCaseInsensitiveNames(true)); err != nil || !validText(q.ID) || !validText(q.ChatInstance) {
		return nil, ErrInvalidInput
	}
	user, err := decodeWebhookUser(fields.From)
	if err != nil {
		return nil, err
	}
	q.From = *user
	if (len(fields.Message) != 0) == (q.InlineMessageID != "") || (q.Data != "") == (q.GameShortName != "") {
		return nil, ErrInvalidInput
	}
	if len(fields.Message) != 0 {
		msg, inaccessible, err := decodeWebhookMessage(fields.Message)
		if err != nil {
			return nil, err
		}
		q.Message = models.MaybeInaccessibleMessage{Type: models.MaybeInaccessibleMessageTypeMessage, Message: msg, InaccessibleMessage: inaccessible}
		if inaccessible != nil {
			q.Message.Type = models.MaybeInaccessibleMessageTypeInaccessibleMessage
		}
	} else if !validText(q.InlineMessageID) {
		return nil, ErrInvalidInput
	}
	return &q, nil
}

// Validate required wire fields that the native SDK collapses to zero values.
// Keep SDK models for the actual decoding; this is not a full API schema.
func validTypedWire(name string, raw jsontext.Value) bool {
	var fields map[string]jsontext.Value
	if json.Unmarshal(raw, &fields) != nil {
		return false
	}
	switch name {
	case "inline_query":
		return validWireUser(fields["from"]) && wireString(fields["query"]) && wireString(fields["offset"])
	case "chosen_inline_result", "chat_join_request", "shipping_query", "purchased_paid_media":
		return validWireUser(fields["from"])
	case "pre_checkout_query":
		return validWireUser(fields["from"]) && wireNonnegativeInt(fields["total_amount"])
	case "business_connection":
		return validWireUser(fields["user"]) && wireBool(fields["is_enabled"])
	case "message_reaction":
		return optionalWireUser(fields["user"]) && fields["old_reaction"].Kind() == '[' && fields["new_reaction"].Kind() == '['
	case "message_reaction_count":
		var reactions []struct {
			TotalCount *int `json:"total_count"`
		}
		if fields["reactions"].Kind() != '[' || json.Unmarshal(fields["reactions"], &reactions) != nil {
			return false
		}
		for _, reaction := range reactions {
			if reaction.TotalCount == nil || *reaction.TotalCount < 0 {
				return false
			}
		}
	case "poll":
		return validWirePoll(raw)
	case "poll_answer":
		return optionalWireUser(fields["user"]) && validWirePollAnswer(fields)
	case "chat_member", "my_chat_member":
		return validWireUser(fields["from"]) && validWireMember(fields["old_chat_member"]) && validWireMember(fields["new_chat_member"])
	}
	return true
}

func validWireUser(raw jsontext.Value) bool {
	var fields struct {
		IsBot *bool `json:"is_bot"`
	}
	if raw.Kind() != '{' || json.Unmarshal(raw, &fields) != nil || fields.IsBot == nil {
		return false
	}
	_, err := decodeWebhookUser(raw)
	return err == nil
}

func optionalWireUser(raw jsontext.Value) bool {
	return len(raw) == 0 || validWireUser(raw)
}

func validWireMember(raw jsontext.Value) bool {
	var member struct {
		User jsontext.Value `json:"user"`
	}
	return raw.Kind() == '{' && json.Unmarshal(raw, &member) == nil && validWireUser(member.User)
}

func wireString(raw jsontext.Value) bool {
	var value string
	return raw.Kind() == '"' && json.Unmarshal(raw, &value) == nil
}

func wireBool(raw jsontext.Value) bool {
	return raw.Kind() == 't' || raw.Kind() == 'f'
}

func wireNonnegativeInt(raw jsontext.Value) bool {
	var value int
	return raw.Kind() == '0' && json.Unmarshal(raw, &value) == nil && value >= 0
}

func validIncomingReaction(r models.ReactionType) bool {
	switch r.Type {
	case models.ReactionTypeTypeEmoji:
		return r.ReactionTypeEmoji != nil && validMessageText(r.ReactionTypeEmoji.Emoji)
	case models.ReactionTypeTypeCustomEmoji:
		return r.ReactionTypeCustomEmoji != nil && validMessageText(r.ReactionTypeCustomEmoji.CustomEmojiID)
	case models.ReactionTypeTypePaid:
		return r.ReactionTypePaid != nil
	default:
		return false
	}
}

func validIncomingReactions(reactions []models.ReactionType) bool {
	if reactions == nil {
		return false
	}
	for _, reaction := range reactions {
		if !validIncomingReaction(reaction) {
			return false
		}
	}
	return true
}

func validIncomingReactionCounts(r *models.MessageReactionCountUpdated) bool {
	if r.MessageID <= 0 || r.Date <= 0 || r.Reactions == nil {
		return false
	}
	for _, reaction := range r.Reactions {
		if reaction.TotalCount < 0 || !validIncomingReaction(reaction.Type) {
			return false
		}
	}
	return true
}

func validWirePayment(raw jsontext.Value) bool {
	var fields struct {
		Currency                string  `json:"currency"`
		TotalAmount             *int    `json:"total_amount"`
		InvoicePayload          string  `json:"invoice_payload"`
		TelegramPaymentChargeID string  `json:"telegram_payment_charge_id"`
		ProviderPaymentChargeID *string `json:"provider_payment_charge_id"`
	}
	return raw.Kind() == '{' && json.Unmarshal(raw, &fields, json.MatchCaseInsensitiveNames(true)) == nil &&
		fields.TotalAmount != nil && *fields.TotalAmount >= 0 &&
		validMessageText(fields.Currency) && validMessageText(fields.InvoicePayload) &&
		validMessageText(fields.TelegramPaymentChargeID) && fields.ProviderPaymentChargeID != nil
}

// Validate required counters/flags before the SDK collapses absence to zero.
func validWirePoll(raw jsontext.Value) bool {
	var fields map[string]jsontext.Value
	if raw.Kind() != '{' || json.Unmarshal(raw, &fields) != nil ||
		!wireString(fields["id"]) || !wireString(fields["question"]) ||
		!wireString(fields["type"]) || !wireNonnegativeInt(fields["total_voter_count"]) ||
		!wireBool(fields["is_closed"]) || !wireBool(fields["is_anonymous"]) ||
		!wireBool(fields["allows_multiple_answers"]) || fields["options"].Kind() != '[' {
		return false
	}
	var options []map[string]jsontext.Value
	if json.Unmarshal(fields["options"], &options) != nil || len(options) == 0 {
		return false
	}
	for _, option := range options {
		if !wireString(option["text"]) || !wireNonnegativeInt(option["voter_count"]) {
			return false
		}
	}
	return true
}

// The pinned SDK also supports persistent option IDs. An explicitly empty
// array is a retracted vote, whereas an absent or null selection is not.
func validWirePollAnswer(fields map[string]jsontext.Value) bool {
	numeric, persistent := fields["option_ids"], fields["option_persistent_ids"]
	if len(numeric) == 0 && len(persistent) == 0 {
		return false
	}
	for _, item := range []struct {
		raw   jsontext.Value
		valid func(jsontext.Value) bool
	}{{numeric, wireNonnegativeInt}, {persistent, wireString}} {
		if len(item.raw) == 0 {
			continue
		}
		var values []jsontext.Value
		if item.raw.Kind() != '[' || json.Unmarshal(item.raw, &values) != nil {
			return false
		}
		for _, value := range values {
			if !item.valid(value) {
				return false
			}
		}
	}
	return true
}

func validPollAnswerOptions(a *models.PollAnswer) bool {
	if a.OptionIDs == nil && a.OptionPersistentIDs == nil {
		return false
	}
	for _, id := range a.OptionIDs {
		if id < 0 {
			return false
		}
	}
	for _, id := range a.OptionPersistentIDs {
		if !validMessageText(id) {
			return false
		}
	}
	return true
}
