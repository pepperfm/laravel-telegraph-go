package telegraph

import (
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"
)

func TestStartLink(t *testing.T) {
	for _, tc := range []struct{ username, payload, want string }{
		{"example_bot", "", "https://t.me/example_bot"},
		{"ExampleBot", "Ab_1-2", "https://t.me/ExampleBot?start=Ab_1-2"},
		{"example_bot", strings.Repeat("x", 64), "https://t.me/example_bot?start=" + strings.Repeat("x", 64)},
		{"@example_bot", "x", ""}, {"example/bot", "x", ""}, {"", "x", ""},
		{"example_bot", strings.Repeat("x", 65), ""}, {"example_bot", "a&b", ""},
		{"example_bot", "a b", ""}, {"example_bot", "a=", ""}, {"example_bot", "猫", ""},
	} {
		got, err := StartLink(tc.username, tc.payload)
		if tc.want == "" {
			if got != "" || !errors.Is(err, ErrInvalidInput) {
				t.Fatal("invalid deep link accepted")
			}
		} else if err != nil || got != tc.want {
			t.Fatal("valid deep link rejected")
		}
	}
}

func TestNotificationMessageRoundTrip(t *testing.T) {
	for _, m := range []Message{
		Text("hello"), HTML("<b>Notice</b>").WithoutPreview(),
		Text("clear").Keyboard(NewKeyboard()),
		HTML("<b>Notice</b>").WithoutPreview().Keyboard(NewKeyboard().Row(NewButton("Open").Action("open").Param("id", "123"), NewButton("Visit").URL("https://example.com")).Flatten()),
	} {
		dto, err := NewNotificationMessage(m)
		if err != nil {
			t.Fatal(err)
		}
		wire, err := json.Marshal(dto)
		if err != nil {
			t.Fatal(err)
		}
		var restored NotificationMessage
		if err := json.Unmarshal(wire, &restored); err != nil {
			t.Fatal(err)
		}
		actual, err := restored.message()
		if err != nil {
			t.Fatal(err)
		}
		again, err := NewNotificationMessage(actual)
		if err != nil {
			t.Fatal(err)
		}
		wire2, err := json.Marshal(again)
		if err != nil || string(wire) != string(wire2) {
			t.Fatal("notification round-trip mismatch")
		}
		if m.hasKeyboard != (restored.Keyboard != nil) {
			t.Fatal("keyboard presence changed")
		}
	}
}
func TestNotificationMessageValidation(t *testing.T) {
	for _, n := range []NotificationMessage{
		{},
		{Text: "x", Keyboard: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{}}}},
		{Text: "x", Keyboard: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "x", URL: "https://example.com", CallbackData: "action:open"}}}}},
		{Text: "x", Keyboard: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "x", CallbackData: "invalid"}}}}},
		{Text: "x", Keyboard: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "x", URL: "https://example.com", Pay: true}}}}},
	} {
		if err := n.Validate(); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("invalid DTO accepted")
		}
	}
	if _, err := NewNotificationMessage(Text("")); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid builder accepted")
	}
}

func TestNotificationNumericChatID(t *testing.T) {
	for _, id := range []string{"1", "123", "-100123", "9007199254740993", "-9007199254740993", "9223372036854775807", "-9223372036854775808"} {
		if !validNumericChatID(id) || !validChatID(id) {
			t.Errorf("valid numeric ID rejected: %q", id)
		}
	}
	for _, id := range []string{"", "0", "-0", "+1", "01", "-01", " 123", "123 ", "1.2", "9223372036854775808", "-9223372036854775809", "@example_channel"} {
		if validNumericChatID(id) {
			t.Errorf("invalid numeric ID accepted: %q", id)
		}
	}
	if !validChatID("@example_channel") {
		t.Fatal("direct username targeting regressed")
	}
}
