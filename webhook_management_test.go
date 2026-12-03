package telegraph

import (
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestWebhookManagementWire(t *testing.T) {
	for _, drop := range []bool{false, true} {
		var calls atomic.Int32
		c := fixtureClient(t, func(rw http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			// The SDK omits multipart entirely for a parameterless delete.
			if r.URL.Path != "/bot123:fixture/deleteWebhook" || drop {
				if err := r.ParseMultipartForm(1 << 20); err != nil {
					t.Error("parse failed")
					rw.WriteHeader(400)
					return
				}
			} else if r.ContentLength > 0 {
				t.Error("unexpected body on parameterless delete")
			}
			switch r.URL.Path {
			case "/bot123:fixture/setWebhook":
				if r.FormValue("url") != "https://example.com/telegraph/bots/1/webhook" || r.FormValue("secret_token") != fixtureWebhookKey || r.FormValue("allowed_updates") != `["message","callback_query"]` {
					t.Error("wrong registration payload")
				}
			case "/bot123:fixture/deleteWebhook":
			default:
				t.Error("unexpected API method")
			}
			if r.MultipartForm != nil && (r.FormValue("drop_pending_updates") == "true") != drop {
				t.Error("wrong drop pending behavior")
			}
			if r.MultipartForm != nil {
				if err := r.MultipartForm.RemoveAll(); err != nil {
					t.Error("cleanup failed")
				}
			}
			reply(t, rw, 200, `{"ok":true,"result":true}`)
		})
		if err := c.RegisterWebhook(t.Context(), "https://example.com/telegraph/bots/1/webhook", fixtureWebhookKey, drop); err != nil {
			t.Fatal(err)
		}
		if err := c.DeleteWebhook(t.Context(), drop); err != nil {
			t.Fatal(err)
		}
		if calls.Load() != 2 {
			t.Fatal("unexpected API calls")
		}
	}
}
func TestWebhookManagementValidation(t *testing.T) {
	c := fixtureClient(t, func(rw http.ResponseWriter, _ *http.Request) {
		t.Error("invalid request reached network")
		rw.WriteHeader(500)
	})
	for _, target := range []string{"http://example.com/telegraph/bots/1/webhook", "https://localhost/telegraph/bots/1/webhook", "https://127.0.0.1/telegraph/bots/1/webhook", "https://10.0.0.1/telegraph/bots/1/webhook", "https://user:pass@example.com/telegraph/bots/1/webhook", "https://example.com/telegraph/bots/1/webhook?x=1", "https://example.com/telegraph/bots/1/webhook#x", "https://example.com:1234/telegraph/bots/1/webhook", "https://example.com/other", "https://example.com/telegraph/bots/2/webhook"} {
		if err := c.RegisterWebhook(t.Context(), target, fixtureWebhookKey, false); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("invalid URL accepted")
		}
	}
	if err := c.RegisterWebhook(t.Context(), "https://example.com/telegraph/bots/1/webhook", "short", false); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("short key accepted")
	}
}
func TestWebhookInfo(t *testing.T) {
	for _, tc := range []struct{ url, want string }{
		{"https://example.com/telegraph/bots/1/webhook", "https://example.com/telegraph/bots/1/webhook"},
		{"https://example.com/private", "[redacted]"},
		{"", ""},
	} {
		c := fixtureClient(t, func(rw http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/bot123:fixture/getWebhookInfo" {
				t.Error("unexpected API method")
			}
			body := `{"ok":true,"result":{"url":"` + tc.url + `","has_custom_certificate":false,"pending_update_count":3,"last_error_message":"private body"}}`
			reply(t, rw, 200, body)
		})
		info, err := c.WebhookInfo(t.Context())
		if err != nil || info == nil || info.URL != tc.want || info.PendingUpdateCount != 3 || strings.Contains(info.LastErrorMessage, "private") {
			t.Fatal("info metadata mismatch")
		}
	}
}

func TestWebhookInfoRequiredFields(t *testing.T) {
	for _, tc := range []struct {
		name, result string
		valid        bool
	}{
		{"disabled", `{"url":"","has_custom_certificate":false,"pending_update_count":0}`, true},
		{"empty", `{}`, false},
		{"missing url", `{"has_custom_certificate":false,"pending_update_count":0}`, false},
		{"missing certificate", `{"url":"","pending_update_count":0}`, false},
		{"missing count", `{"url":"","has_custom_certificate":false}`, false},
		{"null url", `{"url":null,"has_custom_certificate":false,"pending_update_count":0}`, false},
		{"null certificate", `{"url":"","has_custom_certificate":null,"pending_update_count":0}`, false},
		{"null count", `{"url":"","has_custom_certificate":false,"pending_update_count":null}`, false},
		{"negative count", `{"url":"","has_custom_certificate":false,"pending_update_count":-1}`, false},
		{"wrong count type", `{"url":"","has_custom_certificate":false,"pending_update_count":"0"}`, false},
		{"duplicate case", `{"url":"","URL":"https://example.com/telegraph/bots/1/webhook","has_custom_certificate":false,"pending_update_count":0}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fixtureClient(t, func(w http.ResponseWriter, _ *http.Request) { reply(t, w, 200, `{"ok":true,"result":`+tc.result+"}") })
			info, err := c.WebhookInfo(t.Context())
			if tc.valid {
				if err != nil || info == nil || info.URL != "" || info.PendingUpdateCount != 0 {
					t.Fatal("valid disabled webhook rejected")
				}
				return
			}
			var de *DeliveryError
			if info != nil || !errors.As(err, &de) || de.Kind != ProtocolError || !de.Unknown {
				t.Fatal("invalid webhook info accepted")
			}
		})
	}
}
