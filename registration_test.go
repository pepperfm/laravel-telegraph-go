package telegraph

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/laraveltest"
)

func TestRegistrationBoundary(t *testing.T) {
	var nilPackage *Telegraph
	if err := nilPackage.Register(&laravel.Registrar{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("nil package accepted", err)
	}
	if err := New().Register(nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("nil registrar accepted", err)
	}
	var nilTransport *FakeTransport
	invalid := NewWithQueue(QueueOptions{Transport: nilTransport})
	if err := invalid.Register(&laravel.Registrar{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("typed nil transport accepted", err)
	}
	if _, err := nilPackage.Store(t.Context()); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("nil service accepted", err)
	}
	invalidContexts := []context.Context{nil}
	for _, ctx := range invalidContexts {
		if _, err := New().Store(ctx); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("invalid context accepted", err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := New().Store(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled scope reached DB", err)
	}

	opts := func(p *Telegraph) laravel.Options {
		cfg := laraveltest.Config()
		cfg.App.BasePath = t.TempDir()
		cfg.Database.URL = ""
		return laravel.Options{Env: config.NewEnv(nil), Config: cfg, Packages: []laravel.Package{p}}
	}
	a, b := New(), NewWithQueue(QueueOptions{Transport: NewFakeTransport()})
	first, err := laravel.New(opts(a))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := first.Close(); err != nil {
			t.Error(err)
		}
	})
	second, err := laravel.New(opts(b))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := second.Close(); err != nil {
			t.Error(err)
		}
	})
	if From(first.Context(t.Context())) != a || From(second.Context(t.Context())) != b {
		t.Fatal("package services escaped application scope")
	}
	var stdout, stderr bytes.Buffer
	if err := first.Call(first.Context(t.Context()), console.New(nil, &stdout, &stderr), "telegraph:new-bot", "-n"); err == nil {
		t.Fatal("default package implicitly installed console command")
	}
	invalidOptions := opts(invalid)
	if app, err := laravel.New(invalidOptions); err == nil {
		if closeErr := app.Close(); closeErr != nil {
			t.Error(closeErr)
		}
		t.Fatal("native framework accepted invalid package")
	}
	// Native registration rejects two packages registering the same service type.
	duplicate := opts(a)
	duplicate.Packages = append(duplicate.Packages, a)
	if _, err := laravel.Migrations(duplicate); err == nil {
		t.Fatal("duplicate package accepted by migration collection")
	}
	if app, err := laravel.New(duplicate); err == nil {
		if closeErr := app.Close(); closeErr != nil {
			t.Error(closeErr)
		}
		t.Fatal("duplicate package accepted by app")
	}
}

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
