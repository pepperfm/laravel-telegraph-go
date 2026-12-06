package telegraph

import (
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/go-telegram/bot/models"
)

// Button is a value builder for an inline URL or action button.
type Button struct {
	text, link, action string
	params             []CallbackParam
	hasURL, hasAction  bool
}

// NewButton creates a button builder with the given label.
func NewButton(text string) Button { return Button{text: text} }

// URL assigns the link opened when the button is pressed.
func (b Button) URL(link string) Button { b.link = link; b.hasURL = true; return b }

// Action assigns the callback action name.
func (b Button) Action(action string) Button { b.action = action; b.hasAction = true; return b }

// Param appends an ordered callback parameter.
func (b Button) Param(key, value string) Button {
	b.params = append(slices.Clone(b.params), CallbackParam{key, value})
	return b
}
func validURL(link string) bool {
	if strings.ContainsAny(link, "\r\n\t") {
		return false
	}
	u, err := url.Parse(link)
	return err == nil && u.User == nil && u.Hostname() != "" && (u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "tg")
}
func (b Button) build() (models.InlineKeyboardButton, error) {
	if b.text == "" || !utf8.ValidString(b.text) || strings.ContainsRune(b.text, 0) || b.hasURL == b.hasAction {
		return models.InlineKeyboardButton{}, invalidDelivery()
	}
	result := models.InlineKeyboardButton{Text: b.text}
	if b.hasURL {
		if len(b.params) > 0 || !validURL(b.link) {
			return models.InlineKeyboardButton{}, invalidDelivery()
		}
		result.URL = b.link
	} else {
		data, err := EncodeCallback(b.action, b.params...)
		if err != nil {
			return models.InlineKeyboardButton{}, err
		}
		result.CallbackData = data
	}
	return result, nil
}

// Keyboard is an immutable ordered collection of inline rows. Its zero value
// represents an explicit empty keyboard when attached to a message.
type Keyboard struct{ rows [][]Button }

// NewKeyboard creates an empty inline keyboard.
func NewKeyboard() Keyboard { return Keyboard{} }

// Row returns a new keyboard with a copied row.
func (k Keyboard) Row(buttons ...Button) Keyboard {
	k.rows = append(slices.Clone(k.rows), slices.Clone(buttons))
	return k
}

// Flatten returns a keyboard with one button per row, retaining order.
func (k Keyboard) Flatten() Keyboard {
	var flat Keyboard
	for _, row := range k.rows {
		if len(row) == 0 {
			flat.rows = append(flat.rows, nil)
			continue
		}
		for _, button := range row {
			flat.rows = append(flat.rows, []Button{button})
		}
	}
	return flat
}

// Markup produces fresh SDK markup on every call, including an explicit [].
func (k Keyboard) Markup() (*models.InlineKeyboardMarkup, error) {
	markup := &models.InlineKeyboardMarkup{InlineKeyboard: make([][]models.InlineKeyboardButton, 0, len(k.rows))}
	for _, row := range k.rows {
		if len(row) == 0 {
			return nil, invalidDelivery()
		}
		buttons := make([]models.InlineKeyboardButton, 0, len(row))
		for _, b := range row {
			button, err := b.build()
			if err != nil {
				return nil, err
			}
			buttons = append(buttons, button)
		}
		markup.InlineKeyboard = append(markup.InlineKeyboard, buttons)
	}
	return markup, nil
}

// Chunk repacks the existing buttons into rows of at most size buttons.
func (k Keyboard) Chunk(size int) (Keyboard, error) {
	if size <= 0 {
		return Keyboard{}, invalidDelivery()
	}
	var buttons []Button
	for _, row := range k.rows {
		if len(row) == 0 {
			return Keyboard{}, invalidDelivery()
		}
		buttons = append(buttons, row...)
	}
	var result Keyboard
	for start := 0; start < len(buttons); {
		end := start + min(size, len(buttons)-start)
		result.rows = append(result.rows, slices.Clone(buttons[start:end]))
		start = end
	}
	return result, nil
}

// RightToLeft reverses the order within each row without mutating the source.
func (k Keyboard) RightToLeft() Keyboard {
	var result Keyboard
	for _, row := range k.rows {
		copied := slices.Clone(row)
		slices.Reverse(copied)
		result.rows = append(result.rows, copied)
	}
	return result
}

// ReplaceButton replaces all buttons with the given label, retaining their positions.
func (k Keyboard) ReplaceButton(label string, replacement Button) Keyboard {
	var result Keyboard
	for _, row := range k.rows {
		copied := slices.Clone(row)
		for i, button := range copied {
			if button.text == label {
				copied[i] = replacement
			}
		}
		result.rows = append(result.rows, copied)
	}
	return result
}

// DeleteButton removes all buttons with the given label and drops emptied rows.
func (k Keyboard) DeleteButton(label string) Keyboard {
	var result Keyboard
	for _, row := range k.rows {
		if len(row) == 0 {
			result.rows = append(result.rows, nil)
			continue
		}
		copied := slices.DeleteFunc(slices.Clone(row), func(button Button) bool {
			return button.text == label
		})
		if len(copied) != 0 {
			result.rows = append(result.rows, copied)
		}
	}
	return result
}

// CallbackParam is an ordered callback parameter.
type CallbackParam struct{ Key, Value string }

// Callback is decoded data, not permission to invoke a handler.
type Callback struct {
	Action string
	Params []CallbackParam
}

func legacyTrim(s string) string { return strings.Trim(s, " \t\n\r\x00\x0b") }
func validPart(s string, empty bool) bool {
	return (empty || s != "") && utf8.ValidString(s) && !strings.ContainsAny(s, ":;\x00")
}

// EncodeCallback uses the action:name;key:value format. Parameter
// order is preserved; ambiguous delimiters and duplicate keys are rejected.
func EncodeCallback(action string, params ...CallbackParam) (string, error) {
	action = legacyTrim(action)
	if !validPart(action, false) {
		return "", invalidDelivery()
	}
	seen := map[string]bool{"action": true}
	var b strings.Builder
	b.WriteString("action:")
	b.WriteString(action)
	for _, p := range params {
		key, value := legacyTrim(p.Key), legacyTrim(p.Value)
		if !validPart(key, false) || !validPart(value, true) || seen[key] {
			return "", invalidDelivery()
		}
		seen[key] = true
		b.WriteByte(';')
		b.WriteString(key)
		b.WriteByte(':')
		b.WriteString(value)
	}
	result := b.String()
	if len(result) > 64 {
		return "", invalidDelivery()
	}
	return result, nil
}

// DecodeCallback strictly parses a callback, preserving parameter order.
func DecodeCallback(data string) (Callback, error) {
	if len(data) == 0 || len(data) > 64 || !utf8.ValidString(data) {
		return Callback{}, invalidDelivery()
	}
	parts := strings.Split(data, ";")
	var cb Callback
	for i, part := range parts {
		key, value, ok := strings.Cut(part, ":")
		if !ok || key != legacyTrim(key) || value != legacyTrim(value) || !validPart(key, false) || !validPart(value, true) {
			return Callback{}, invalidDelivery()
		}
		if i == 0 {
			if key != "action" || value == "" {
				return Callback{}, invalidDelivery()
			}
			cb.Action = value
		} else {
			cb.Params = append(cb.Params, CallbackParam{key, value})
		}
	}
	encoded, err := EncodeCallback(cb.Action, cb.Params...)
	if err != nil || encoded != data {
		return Callback{}, invalidDelivery()
	}
	return cb, nil
}
