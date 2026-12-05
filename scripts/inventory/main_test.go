package main

import (
	"testing"
)

func TestInventoryValidation(t *testing.T) {
	a := Symbol{ID: "bot.Bot.SendPhoto", Kind: "method", Signature: "func()"}
	b := Symbol{ID: "bot.Bot.SendMessage", Kind: "method", Signature: "func()"}
	source := []Symbol{a, b}
	changed := a
	changed.Signature = "func(int)"
	for _, tc := range []struct {
		name      string
		version   string
		rows      []Symbol
		wantError bool
	}{
		{"complete", "v1.31.1", []Symbol{a, b}, false},
		{"missing", "v1.31.1", []Symbol{a}, true},
		{"duplicate", "v1.31.1", []Symbol{a, a}, true},
		{"changed signature", "v1.31.1", []Symbol{changed, b}, true},
		{"pin drift", "v1.31.0", []Symbol{a, b}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validate(Matrix{SDKVersion: tc.version, Rows: tc.rows}, "v1.31.1", source)
			if (err != nil) != tc.wantError {
				t.Fatalf("validate() = %v, wantError = %v", err, tc.wantError)
			}
		})
	}
}
