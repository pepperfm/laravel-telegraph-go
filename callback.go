package telegraph

import (
	"strings"
	"unicode/utf8"
)

// CallbackParam is an ordered legacy Telegraph callback parameter.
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

// EncodeCallback uses the legacy action:name;key:value format. Parameter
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

// DecodeCallback strictly parses a legacy callback, preserving parameter order.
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
