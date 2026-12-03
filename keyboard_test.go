package telegraph

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestKeyboardValueBuilders(t *testing.T) {
	base := NewButton("Open").Action("open").Param("id", "123")
	left := base.Param("option", "a")
	right := base.Param("option", "b")
	row := []Button{left, right}
	original := NewKeyboard().Row(row...)
	row[0] = NewButton("Mutated")
	extended := original.Row(NewButton("Site").URL("https://example.com"))
	markup, err := extended.Markup()
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(markup)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"inline_keyboard":[[{"text":"Open","callback_data":"action:open;id:123;option:a"},{"text":"Open","callback_data":"action:open;id:123;option:b"}],[{"text":"Site","url":"https://example.com"}]]}`
	if string(encoded) != want {
		t.Fatalf("wire keyboard mismatch: %s", encoded)
	}
	markup.InlineKeyboard[0][0].Text = "modified result"
	flat, err := extended.Flatten().Markup()
	if err != nil || len(flat.InlineKeyboard) != 3 || flat.InlineKeyboard[0][0].Text != "Open" || flat.InlineKeyboard[1][0].CallbackData != "action:open;id:123;option:b" {
		t.Fatal("flatten order or aliasing")
	}
	old, err := original.Markup()
	if err != nil || len(old.InlineKeyboard) != 1 || old.InlineKeyboard[0][0].Text != "Open" {
		t.Fatal("original mutated")
	}
	empty, err := NewKeyboard().Markup()
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(empty)
	if err != nil || string(data) != `{"inline_keyboard":[]}` {
		t.Fatal("empty keyboard must be []")
	}
}
func TestInvalidKeyboard(t *testing.T) {
	for _, b := range []Button{
		NewButton(""), NewButton("X"), NewButton("X").URL("https://example.com").Action("x"),
		NewButton("X").URL("javascript:alert(1)"), NewButton("X").URL("https://user:pass@example.com"),
		NewButton("X").URL("https://example.com").Param("x", "y"),
		NewButton("X").Action("x").Param("x", "1").Param("x", "2"),
	} {
		if _, err := NewKeyboard().Row(b).Markup(); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("invalid button accepted")
		}
	}
	if _, err := NewKeyboard().Row().Markup(); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("empty row accepted")
	}
}
