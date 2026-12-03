package telegraph

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestCallbackCodec(t *testing.T) {
	params := []CallbackParam{{" id ", " 123 "}, {"empty", ""}, {"lang", "猫"}}
	data, err := EncodeCallback(" open ", params...)
	if err != nil || data != "action:open;id:123;empty:;lang:猫" {
		t.Fatalf("legacy encoding mismatch: %v", err)
	}
	decoded, err := DecodeCallback(data)
	want := Callback{Action: "open", Params: []CallbackParam{{"id", "123"}, {"empty", ""}, {"lang", "猫"}}}
	if err != nil || !reflect.DeepEqual(decoded, want) {
		t.Fatal("decode mismatch")
	}
	for _, tc := range []struct {
		name, value string
		valid       bool
	}{
		{"64 bytes", strings.Repeat("x", 57), true},
		{"65 bytes", strings.Repeat("x", 58), false},
		{"unicode64", strings.Repeat("猫", 19), true},
		{"unicode67", strings.Repeat("猫", 20), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := EncodeCallback(tc.value)
			if (err == nil) != tc.valid {
				t.Fatal("unexpected encoding limit")
			}
			if tc.valid {
				if len(s) != 64 {
					t.Fatal("fixture byte count")
				}
				if _, err := DecodeCallback(s); err != nil {
					t.Fatal("valid limit rejected")
				}
			}
		})
	}
	for _, raw := range []string{"", "x:a", "action:", "action:a;", "action:a;x", "action:a;x:1;x:2", "action:a;action:b", "action:a;x:a:b", "action:a;x: a", "action:a;:x", "action:a;x:\x00", "action:\xff", "action:" + strings.Repeat("x", 58)} {
		if _, err := DecodeCallback(raw); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("invalid callback accepted")
		}
	}
	for _, p := range []CallbackParam{{"action", "b"}, {"x:y", "a"}, {"x", "a;b"}, {"x", "a:b"}, {"", "a"}} {
		if _, err := EncodeCallback("a", p); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("invalid parameter accepted")
		}
	}
}
