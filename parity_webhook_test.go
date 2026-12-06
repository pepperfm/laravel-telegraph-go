package telegraph

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const parityWebhookTarget = "https://example.com/telegraph/bots/1/webhook"
const fixtureMe = `{"ok":true,"result":{"id":123,"is_bot":true,"first_name":"Example","username":"fixture_bot","active_usernames":["alias_bot"]}}`

func parityClientOptions(t *testing.T) {
	t.Run("separate files endpoint", paritySeparateFilesEndpoint)
	t.Run("polling timeout and allowed updates are independent", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
		defer cancel()
		var calls atomic.Int32
		allowed := bot.AllowedUpdates{models.AllowedUpdateInlineQuery}
		c, err := NewClientWithOptions(Bot{Token: "123:fixture"}, ClientOptions{
			Timeout: 40 * time.Millisecond, PollTimeout: 3 * time.Second, AllowedUpdates: allowed,
			Transport: mediaTestTransport(func(r *http.Request) (*http.Response, error) {
				calls.Add(1)
				defer cancel()
				if !strings.HasSuffix(r.URL.Path, "/getUpdates") {
					t.Error("unexpected SDK call")
				}
				if err := r.ParseMultipartForm(1 << 20); err != nil {
					return nil, err
				}
				defer func() {
					if err := r.MultipartForm.RemoveAll(); err != nil {
						t.Error("multipart cleanup")
					}
				}()
				if r.FormValue("timeout") != "2" || r.FormValue("allowed_updates") != `["inline_query"]` {
					t.Error("poll options lost")
				}
				deadline, ok := r.Context().Deadline()
				if !ok || time.Until(deadline) < 2*time.Second || time.Until(deadline) > 4*time.Second {
					t.Error("wrong polling deadline")
				}
				return nil, context.Canceled
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
		allowed[0] = models.AllowedUpdateMessage
		if c.http.Timeout != 40*time.Millisecond {
			t.Fatal("send timeout changed")
		}
		c.sdk.Start(ctx)
		if calls.Load() != 1 {
			t.Fatalf("poll requests: %d", calls.Load())
		}
		requireInvalid(t, func() error {
			_, err := NewClientWithOptions(Bot{Token: "123:fixture"}, ClientOptions{PollTimeout: time.Second})
			return err
		}())
	})

	t.Run("explicit initialization through configured proxy", func(t *testing.T) {
		var calls atomic.Int32
		proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if r.URL.Host != "127.0.0.1:1" || r.URL.Path != "/api/v1/bot123:fixture/getMe" || r.Method != http.MethodPost ||
				r.Header.Get("Proxy-Authorization") != "Basic dXNlcjpwYXNz" {
				t.Error("unexpected proxy request")
			}
			reply(t, w, http.StatusOK, fixtureMe)
		}))
		t.Cleanup(proxy.Close)
		var diagnostics []ClientDiagnostic
		options := ClientOptions{
			Endpoint: "http://127.0.0.1:1/api/v1/", ProxyURL: strings.Replace(proxy.URL, "http://", "http://user:pass@", 1),
			Timeout: time.Second, ConnectTimeout: 250 * time.Millisecond,
			Diagnostics: func(d ClientDiagnostic) { diagnostics = append(diagnostics, d) },
		}
		c, err := NewClientWithOptions(Bot{ID: 1, Token: "123:fixture"}, options)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.CloseIdleConnections)
		if calls.Load() != 0 || c.http.Timeout != time.Second {
			t.Fatal("construction performed I/O or lost timeout")
		}
		me, err := c.Initialize(t.Context())
		if err != nil || me == nil || me.ID != 123 || me.Username != "fixture_bot" ||
			!slices.Equal(me.ActiveUsernames, []string{"alias_bot"}) || calls.Load() != 1 {
			t.Fatalf("initialization failed: %v", err)
		}
		if !slices.Equal(diagnostics, []ClientDiagnostic{{HTTPStatus: 200}}) {
			t.Fatal("wrong diagnostics")
		}
		formatted := fmt.Sprintf("%+v %#v %+v %#v", options, options, c, c)
		if strings.Contains(formatted, "pass") || strings.Contains(formatted, "123:fixture") || strings.Contains(formatted, "127.0.0.1") {
			t.Fatal("configuration leaked through formatting")
		}
	})

	t.Run("error metadata and pre-cancel", func(t *testing.T) {
		var events []ClientDiagnostic
		c, err := NewClientWithOptions(Bot{Token: "123:fixture"}, ClientOptions{
			Transport: mediaTestTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != "api.telegram.org" || r.GetBody != nil {
					t.Error("wrong default endpoint or replayable request")
				}
				return &http.Response{StatusCode: 401, Body: webhookTestBody(`{"ok":false,"error_code":401,"description":"fixture data 123:fixture"}`)}, nil
			}),
			Diagnostics: func(d ClientDiagnostic) { events = append(events, d) },
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := c.Initialize(ctx); !errors.Is(err, context.Canceled) || len(events) != 0 {
			t.Fatalf("pre-canceled request: %v", err)
		}
		if _, err := c.Initialize(t.Context()); !errors.Is(err, bot.ErrorUnauthorized) || strings.Contains(fmt.Sprint(err), "fixture") {
			t.Fatalf("unsafe or unexpected error: %v", err)
		}
		if !slices.Equal(events, []ClientDiagnostic{{HTTPStatus: 401, APICode: 401, Kind: APIError}}) {
			t.Fatal("wrong redacted diagnostics")
		}
	})

	t.Run("options validated before I/O", func(t *testing.T) {
		for _, options := range []ClientOptions{
			{Endpoint: "http://example.test"}, {Endpoint: (&url.URL{Scheme: "https", Host: "example.test", User: url.User("fixture")}).String()}, {Endpoint: "https://example.test/%2e%2e"},
			{Endpoint: "https://example.test/base/../other"}, {Endpoint: "https://example.test?#"}, {ProxyURL: "file:///tmp/fixture"},
			{ProxyURL: "http://127.0.0.1:1", Transport: &http.Transport{}}, {Transport: (*http.Transport)(nil)},
			{Timeout: -time.Second}, {ConnectTimeout: -time.Second}, {AllowedUpdates: bot.AllowedUpdates{"message", "message"}},
		} {
			_, err := NewClientWithOptions(Bot{Token: "123:fixture"}, options)
			requireInvalid(t, err)
		}
	})

	t.Run("download uses the same base and enforces size and redirects", func(t *testing.T) {
		for _, mode := range []string{"ok", "redirect", "oversize"} {
			t.Run(mode, func(t *testing.T) {
				var calls atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					switch {
					case r.Method == http.MethodPost && r.URL.Path == "/gateway/bot123:fixture/getFile":
						reply(t, w, 200, `{"ok":true,"result":{"file_id":"fixture","file_unique_id":"unique","file_path":"docs/a.txt","file_size":3}}`)
					case r.Method == http.MethodGet && r.URL.Path == "/gateway/file/bot123:fixture/docs/a.txt":
						switch mode {
						case "ok":
							reply(t, w, 200, "abc")
						case "redirect":
							http.Redirect(w, r, "/unexpected", http.StatusFound)
						case "oversize":
							reply(t, w, 200, "abcd")
						}
					default:
						t.Error("unexpected file request")
						w.WriteHeader(500)
					}
				}))
				t.Cleanup(server.Close)
				c, err := NewClientWithOptions(Bot{Token: "123:fixture"}, ClientOptions{
					Endpoint: server.URL + "/gateway/", Transport: loopbackTransport(server.Listener.Addr().String()),
				})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(c.CloseIdleConnections)
				var dst bytes.Buffer
				n, err := c.DownloadFile(t.Context(), "fixture", &dst)
				if mode == "ok" {
					if err != nil || n != 3 || dst.String() != "abc" {
						t.Fatalf("download failed: %v", err)
					}
				} else if err == nil || n != 0 || dst.Len() != 0 {
					t.Fatal("unsafe download accepted")
				}
				if calls.Load() != 2 {
					t.Fatal("unexpected download request count")
				}
			})
		}
	})
}

func paritySetWebhook(t *testing.T) {
	base := map[string]string{"url": parityWebhookTarget, "secret_token": fixtureWebhookKey, "allowed_updates": `["inline_query","chat_member"]`, "max_connections": "12", "drop_pending_updates": "true"}
	c := parityWire(t, "setWebhook", base, parityOK)
	updates := []string{models.AllowedUpdateInlineQuery, models.AllowedUpdateChatMember}
	if err := c.RegisterWebhookWithOptions(t.Context(), parityWebhookTarget, fixtureWebhookKey, WebhookRegistrationOptions{
		AllowedUpdates: updates, MaxConnections: 12, DropPendingUpdates: true,
	}); err != nil {
		t.Fatal(err)
	}
	for _, options := range []WebhookRegistrationOptions{{MaxConnections: 101}, {MaxConnections: -1}, {AllowedUpdates: []string{"bad value"}}} {
		requireInvalid(t, c.RegisterWebhookWithOptions(t.Context(), parityWebhookTarget, fixtureWebhookKey, options))
	}

	t.Run("client defaults are snapshotted and explicit empty overrides them", func(t *testing.T) {
		var calls int
		allowed := bot.AllowedUpdates{models.AllowedUpdateChatJoinRequest}
		c, err := NewClientWithOptions(Bot{ID: 1, Token: "123:fixture"}, ClientOptions{
			AllowedUpdates: allowed,
			Transport: mediaTestTransport(func(r *http.Request) (*http.Response, error) {
				expected := []string{`["chat_join_request"]`, `[]`, `["message","callback_query"]`}
				if err := r.ParseMultipartForm(1 << 20); err != nil {
					return nil, err
				}
				defer func() {
					if err := r.MultipartForm.RemoveAll(); err != nil {
						t.Error("form cleanup")
					}
				}()
				if calls >= len(expected) || r.FormValue("allowed_updates") != expected[calls] {
					t.Error("unexpected allowed updates")
				}
				calls++
				return &http.Response{StatusCode: 200, Body: webhookTestBody(parityOK)}, nil
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
		allowed[0] = models.AllowedUpdateMessage
		for _, options := range []WebhookRegistrationOptions{{}, {AllowedUpdates: []string{}}} {
			if err := c.RegisterWebhookWithOptions(t.Context(), parityWebhookTarget, fixtureWebhookKey, options); err != nil {
				t.Fatal(err)
			}
		}
		if err := c.RegisterWebhook(t.Context(), parityWebhookTarget, fixtureWebhookKey, false); err != nil || calls != 3 {
			t.Fatalf("legacy or configured registration failed: %v", err)
		}
	})
	t.Run("false result", func(t *testing.T) {
		c := parityWire(t, "setWebhook", base, `{"ok":true,"result":false}`)
		requireProtocol(t, c.RegisterWebhookWithOptions(t.Context(), parityWebhookTarget, fixtureWebhookKey, WebhookRegistrationOptions{
			AllowedUpdates: updates, MaxConnections: 12, DropPendingUpdates: true,
		}))
	})
}

func parityDeleteWebhook(t *testing.T) {
	t.Run("explicit drop", func(t *testing.T) {
		c := parityWire(t, "deleteWebhook", map[string]string{"drop_pending_updates": "true"}, parityOK)
		if err := c.DeleteWebhook(t.Context(), true); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("retain pending", func(t *testing.T) {
		c := parityWire(t, "deleteWebhook", nil, `{"ok":true,"result":false}`)
		requireProtocol(t, c.DeleteWebhook(t.Context(), false))
	})
	t.Run("Telegram error", func(t *testing.T) {
		c := parityWire(t, "deleteWebhook", nil, `{"ok":false,"error_code":429,"description":"fixture secret","parameters":{"retry_after":5}}`)
		var delivery *DeliveryError
		err := c.DeleteWebhook(t.Context(), false)
		if !errors.Is(err, bot.ErrorTooManyRequests) || !errors.As(err, &delivery) || delivery.RetryAfter != 5 || strings.Contains(fmt.Sprint(err), "secret") {
			t.Fatalf("wrong API error: %v", err)
		}
	})
}

func parityWebhookInfo(t *testing.T) {
	c := parityWire(t, "getWebhookInfo", nil, `{"ok":true,"result":{"url":"https://example.com/token-bearing","has_custom_certificate":true,"pending_update_count":4,"last_error_message":"private data","max_connections":12,"allowed_updates":["inline_query"]}}`)
	info, err := c.WebhookInfo(t.Context())
	if err != nil || info == nil || info.URL != "[redacted]" || info.LastErrorMessage != "" || !info.HasCustomCertificate ||
		info.PendingUpdateCount != 4 || info.MaxConnections != 12 || !slices.Equal(info.AllowedUpdates, []string{models.AllowedUpdateInlineQuery}) {
		t.Fatalf("wrong webhook info: %v", err)
	}
	t.Run("missing required fields", func(t *testing.T) {
		c := parityWire(t, "getWebhookInfo", nil, `{"ok":true,"result":{"pending_update_count":0}}`)
		_, err := c.WebhookInfo(t.Context())
		requireProtocol(t, err)
	})
}

func webhookTestBody(body string) io.ReadCloser {
	return io.NopCloser(strings.NewReader(body))
}

func parityWebhookIngress(t *testing.T) {
	t.Run("auth before body and database", TestWebhookRejectedRequests)
	t.Run("strict JSON and body bounds", TestWebhookInvalidUpdates)
	t.Run("bot policy and safe failures", TestWebhookConfigAndFailures)
	t.Run("native Laravel route", TestWebhookLaravelRoute)
}

func parityWebhookRouting(t *testing.T) {
	t.Run("policy and single middleware invocation", parityTypedRouteSafety)
	t.Run("legacy command and callback", TestWebhookDispatch)
	t.Run("legacy command entities", TestWebhookCommandEntities)
	t.Run("concurrent legacy routing", TestWebhookConcurrentDispatch)
	t.Run("native typed routes and middleware", func(t *testing.T) {
		var order []string
		cfg := WebhookConfig{Policy: func(_ context.Context, e UpdateContext) error {
			order = append(order, "policy")
			if e.Update.InlineQuery == nil || e.From == nil || e.Chat != nil || e.StoredChat != nil {
				t.Error("typed context mismatch")
			}
			return nil
		}}
		w, store := webhookFixture(t, cfg)
		w.middlewares = []UpdateMiddleware{
			func(ctx context.Context, e UpdateContext, next UpdateHandler) error {
				order = append(order, "outer")
				err := next(ctx, e)
				order = append(order, "after")
				return err
			},
			func(ctx context.Context, e UpdateContext, next UpdateHandler) error {
				order = append(order, "inner")
				return next(ctx, e)
			},
		}
		match := func(u *models.Update) bool { return u.InlineQuery != nil }
		handler := func(context.Context, UpdateContext) error { order = append(order, "handler"); return nil }
		if err := w.RegisterUpdate("first", match, handler); err != nil {
			t.Fatal(err)
		}
		if err := w.RegisterUpdate("second", match, func(context.Context, UpdateContext) error { order = append(order, "second"); return nil }); err != nil {
			t.Fatal(err)
		}
		if err := w.RegisterUpdate("first", match, handler); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("duplicate route accepted")
		}
		body := `{"update_id":123,"inline_query":{"id":"fixture","from":{"id":9007199254740993,"is_bot":false,"first_name":"Example"},"query":"test","offset":""}}`
		if out := invokeWebhook(w, webhookRequest(t, w, body)); out.Code != 200 || !slices.Equal(order, []string{"policy", "outer", "inner", "handler", "after"}) || store.writes.Load() != 0 {
			t.Fatal("typed dispatch or middleware order mismatch")
		}
		order = nil
		if !w.UnregisterUpdate("first") || w.UnregisterUpdate("first") {
			t.Fatal("route removal mismatch")
		}
		if out := invokeWebhook(w, webhookRequest(t, w, body)); out.Code != 200 || !slices.Equal(order, []string{"policy", "outer", "inner", "second", "after"}) {
			t.Fatal("unregister did not change next dispatch")
		}
	})
}

func parityTypedUpdates(t *testing.T) {
	const user = `{"id":9007199254740993,"is_bot":false,"first_name":"Example"}`
	const chat = `{"id":-9007199254740993,"type":"supergroup"}`
	const msg = `"message_id":42,"date":1,"chat":` + chat + `,"from":` + user
	const member = `{"status":"member","user":` + user + `}`
	const membership = `{"chat":` + chat + `,"from":` + user + `,"date":1,"old_chat_member":` + member + `,"new_chat_member":` + member + `}`
	cases := []struct {
		name, body string
		check      func(*models.Update) bool
	}{
		{"message", `"message":{` + msg + `,"text":"hello"}`, func(u *models.Update) bool { return u.Message != nil && u.Message.Text == "hello" }},
		{"business", `"business_message":{` + msg + `,"business_connection_id":"fixture"}`, func(u *models.Update) bool {
			return u.BusinessMessage != nil && u.BusinessMessage.BusinessConnectionID == "fixture"
		}},
		{"edited", `"edited_message":{` + msg + `,"text":"edited"}`, func(u *models.Update) bool { return u.EditedMessage != nil && u.EditedMessage.Text == "edited" }},
		{"migration", `"message":{` + msg + `,"migrate_to_chat_id":-9007199254740995}`, func(u *models.Update) bool { return u.Message != nil && u.Message.MigrateToChatID == -9007199254740995 }},
		{"write access", `"message":{` + msg + `,"write_access_allowed":{"from_request":true,"web_app_name":"Example","from_attachment_menu":true}}`, func(u *models.Update) bool {
			return u.Message != nil && u.Message.WriteAccessAllowed != nil && u.Message.WriteAccessAllowed.FromRequest && u.Message.WriteAccessAllowed.WebAppName == "Example" && u.Message.WriteAccessAllowed.FromAttachmentMenu
		}},
		{"successful payment", `"message":{` + msg + `,"successful_payment":{"currency":"XTR","total_amount":10,"invoice_payload":"fixture","telegram_payment_charge_id":"charge","provider_payment_charge_id":"provider"}}`, func(u *models.Update) bool {
			return u.Message != nil && u.Message.SuccessfulPayment != nil && u.Message.SuccessfulPayment.TotalAmount == 10
		}},
		{"reaction", `"message_reaction":{"chat":` + chat + `,"message_id":42,"user":` + user + `,"date":1,"old_reaction":[],"new_reaction":[{"type":"emoji","emoji":"👍"}]}`, func(u *models.Update) bool {
			return u.MessageReaction != nil && len(u.MessageReaction.NewReaction) == 1
		}},
		{"precheckout", `"pre_checkout_query":{"id":"fixture","from":` + user + `,"currency":"XTR","total_amount":10,"invoice_payload":"fixture"}`, func(u *models.Update) bool { return u.PreCheckoutQuery != nil && u.PreCheckoutQuery.TotalAmount == 10 }},
		{"inline", `"inline_query":{"id":"fixture","from":` + user + `,"query":"hello","offset":""}`, func(u *models.Update) bool { return u.InlineQuery != nil && u.InlineQuery.Query == "hello" }},
		{"poll", `"poll":{"id":"fixture","question":"Question","options":[{"text":"A","voter_count":1}],"total_voter_count":1,"is_closed":false,"is_anonymous":true,"type":"regular","allows_multiple_answers":false}`, func(u *models.Update) bool { return u.Poll != nil && len(u.Poll.Options) == 1 }},
		{"poll answer", `"poll_answer":{"poll_id":"fixture","user":` + user + `,"option_ids":[0]}`, func(u *models.Update) bool {
			return u.PollAnswer != nil && slices.Equal(u.PollAnswer.OptionIDs, []int{0})
		}},
		{"join request", `"chat_join_request":{"chat":` + chat + `,"from":` + user + `,"user_chat_id":9007199254740993,"date":1}`, func(u *models.Update) bool {
			return u.ChatJoinRequest != nil && u.ChatJoinRequest.UserChatID == 9007199254740993
		}},
		{"member", `"chat_member":` + membership, func(u *models.Update) bool { return u.ChatMember != nil }},
		{"bot status", `"my_chat_member":` + membership, func(u *models.Update) bool { return u.MyChatMember != nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { checkTypedFixture(t, tc.body, tc.check) })
	}
}

func checkTypedFixture(t *testing.T, body string, check func(*models.Update) bool) {
	t.Helper()
	if !validPollingBatch([]byte(`[{"update_id":9007199254740993,` + body + ` }]`)) {
		t.Fatal("valid native update rejected by polling decoder agreement")
	}
	w, store := webhookFixture(t, WebhookConfig{})
	var calls int
	err := w.RegisterUpdate("typed", func(*models.Update) bool { return true }, func(_ context.Context, e UpdateContext) error {
		calls++
		if e.Update.ID != 9007199254740993 || !check(e.Update) {
			t.Error("typed data lost")
		}
		if e.From != nil && e.From.ID != 9007199254740993 {
			t.Error("sender ID lost")
		}
		if e.Chat != nil && e.Chat.ID != -9007199254740993 {
			t.Error("chat ID lost")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	out := invokeWebhook(w, webhookRequest(t, w, `{"update_id":9007199254740993,`+body+`}`))
	if out.Code != 200 || calls != 1 || store.writes.Load() != 0 {
		t.Fatalf("typed dispatch status=%d calls=%d", out.Code, calls)
	}
}

func paritySeparateFilesEndpoint(t *testing.T) {
	var calls int
	c, err := NewClientWithOptions(Bot{Token: "123:fixture"}, ClientOptions{
		Endpoint: "https://api.example.test/base", FilesEndpoint: "https://files.example.test/assets",
		Transport: mediaTestTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			switch calls {
			case 1:
				if r.URL.Host != "api.example.test" || r.URL.Path != "/base/bot123:fixture/getFile" || r.Method != http.MethodPost {
					t.Error("wrong API origin")
				}
				return &http.Response{StatusCode: 200, Body: webhookTestBody(`{"ok":true,"result":{"file_id":"fixture","file_unique_id":"unique","file_path":"docs/a.txt","file_size":3}}`)}, nil
			case 2:
				if r.URL.Host != "files.example.test" || r.URL.Path != "/assets/file/bot123:fixture/docs/a.txt" || r.Method != http.MethodGet {
					t.Error("wrong file origin")
				}
				return &http.Response{StatusCode: 200, Body: webhookTestBody("abc"), ContentLength: 3}, nil
			default:
				t.Error("unexpected request")
				return nil, errors.New("unexpected request")
			}
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	var dst bytes.Buffer
	n, err := c.DownloadFile(t.Context(), "fixture", &dst)
	if err != nil || n != 3 || dst.String() != "abc" || calls != 2 {
		t.Fatalf("separate file endpoint: %v", err)
	}
	_, err = NewClientWithOptions(Bot{Token: "123:fixture"}, ClientOptions{FilesEndpoint: "https://files.example.test/../unsafe"})
	requireInvalid(t, err)
}

func parityTypedRouteSafety(t *testing.T) {
	for _, denied := range []bool{false, true} {
		t.Run(fmt.Sprint(denied), func(t *testing.T) {
			var policy, middleware, handled int
			cfg := WebhookConfig{BotID: 1, Secret: fixtureWebhookKey, Policy: func(context.Context, UpdateContext) error {
				policy++
				if denied {
					return ErrWebhookRejected
				}
				return nil
			}}
			opts := WebhookOptions{Middlewares: []UpdateMiddleware{func(ctx context.Context, e UpdateContext, next UpdateHandler) error {
				middleware++
				if err := next(ctx, e); err != nil {
					return err
				}
				return next(ctx, e)
			}}}
			w, err := NewWebhookWithOptions(cfg, opts, Command("start", func(context.Context, UpdateContext) error { handled++; return nil }))
			if err != nil {
				t.Fatal(err)
			}
			fixture, _ := webhookFixture(t, WebhookConfig{})
			w.openStore, w.newClient = fixture.openStore, fixture.newClient
			opts.Middlewares[0] = nil // constructor must snapshot the middleware list
			out := invokeWebhook(w, webhookRequest(t, w, startUpdate))
			if denied {
				if out.Code != 403 || policy != 1 || middleware != 0 || handled != 0 {
					t.Fatal("policy bypass")
				}
			} else if out.Code != 500 || policy != 1 || middleware != 1 || handled != 1 {
				t.Fatal("duplicate handler invocation")
			}
		})
	}
}
