package telegraph

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/go-telegram/bot/models"
)

// Decode only the MVP update types. Inspect the top-level discriminator before
// decoding SDK models so unsupported updates cannot be mixed with a command.
func decodeWebhookUpdate(body []byte) (*models.Update, error) {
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
		case "message":
			msg, inaccessible, err := decodeWebhookMessage(raw)
			if err != nil || inaccessible != nil {
				return nil, ErrInvalidInput
			}
			u.Message = msg
		case "callback_query":
			q, err := decodeWebhookCallback(raw)
			if err != nil {
				return nil, err
			}
			u.CallbackQuery = q
		}
	}
	return u, nil
}

type messageFields struct {
	Date *int           `json:"date"`
	From jsontext.Value `json:"from"`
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
		q.Message = models.MaybeInaccessibleMessage{Message: msg, InaccessibleMessage: inaccessible}
		if inaccessible != nil {
			q.Message.Type = models.MaybeInaccessibleMessageTypeInaccessibleMessage
		}
	} else if !validText(q.InlineMessageID) {
		return nil, ErrInvalidInput
	}
	return &q, nil
}
