package telegraph

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
)

func TestBotRedaction(t *testing.T) {
	b := Bot{ID: 1, Token: rand.Text()}
	for _, value := range []any{b, &b, Chat{ID: 2, Bot: &b}} {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal("marshal failed")
		}
		for _, out := range []string{string(data), fmt.Sprintf("%v", value), fmt.Sprintf("%+v", value), fmt.Sprintf("%#v", value)} {
			if strings.Contains(out, b.Token) {
				t.Fatal("credential exposed in diagnostics")
			}
		}
	}
}

func TestPackageRegistration(t *testing.T) {
	p := New()
	options := laravel.Options{Packages: []laravel.Package{p}, Env: config.NewEnv(nil), Config: laraveltest.Config()}
	options.Config.App.BasePath = t.TempDir()
	options.Config.Database.URL = ""
	for range 2 {
		migrations, err := laravel.Migrations(options)
		if err != nil || len(migrations) != 1 || migrations[0].Name != migrationName || migrations[0].NoTransaction {
			t.Fatalf("package migration registration failed: %v", err)
		}
	}
	app, err := laravel.New(options)
	if err != nil {
		t.Fatalf("package registration failed: %v", err)
	}
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Error("app close failed")
		}
	})
	if From(app.Context(t.Context())) != p {
		t.Fatal("registered service not resolved")
	}
}

func TestInvalidStore(t *testing.T) {
	if _, err := NewStore(t.Context(), nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("nil connection accepted")
	}
	var s *Store
	if _, err := s.FindBot(t.Context(), 1); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("nil store accepted")
	}
}
