package telegraph

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/go-telegram/bot/models"
)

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
