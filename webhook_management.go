package telegraph

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

var webhookSecretPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,256}$`)

func validWebhookSecret(secret string) bool { return webhookSecretPattern.MatchString(secret) }

func validWebhookURL(target string) bool {
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" || u.Path == "" || strings.Contains(target, "#") {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			return false
		}
	} else if !strings.Contains(host, ".") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".localhost") {
		return false
	}
	switch u.Port() {
	case "", "443", "80", "88", "8443":
		return true
	default:
		return false
	}
}

// WebhookRegistrationOptions controls Telegram's webhook subscription.
// A nil AllowedUpdates uses the client default, or message and callback_query
// when no client default was supplied. An empty non-nil slice sends [].
type WebhookRegistrationOptions struct {
	MaxConnections     int
	AllowedUpdates     []string
	DropPendingUpdates bool
}

// RegisterWebhook registers the legacy update types and a separate webhook secret.
// Pending updates are retained unless dropPending is explicitly true.
func (c *Client) RegisterWebhook(ctx context.Context, target, secret string, dropPending bool) error {
	return c.RegisterWebhookWithOptions(ctx, target, secret, WebhookRegistrationOptions{
		AllowedUpdates:     []string{models.AllowedUpdateMessage, models.AllowedUpdateCallbackQuery},
		DropPendingUpdates: dropPending,
	})
}

// RegisterWebhookWithOptions sets a webhook for this client's canonical bot
// route. MaxConnections is optional (zero) or in Telegram's public range [1,100].
func (c *Client) RegisterWebhookWithOptions(ctx context.Context, target, secret string, options WebhookRegistrationOptions) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	u, err := url.Parse(target)
	if err != nil || c.botID <= 0 || !validWebhookURL(target) || u.EscapedPath() != webhookPath(c.botID) ||
		!validWebhookSecret(secret) || options.MaxConnections < 0 || options.MaxConnections > 100 {
		return invalidDelivery()
	}
	updates := options.AllowedUpdates
	if updates == nil {
		updates = c.allowedUpdates
	}
	if updates == nil {
		updates = []string{models.AllowedUpdateMessage, models.AllowedUpdateCallbackQuery}
	}
	if !validAllowedUpdates(updates) {
		return invalidDelivery()
	}
	ok, err := c.sdk.SetWebhook(ctx, &bot.SetWebhookParams{
		URL: target, SecretToken: secret, AllowedUpdates: slices.Clone(updates), MaxConnections: options.MaxConnections,
		DropPendingUpdates: options.DropPendingUpdates,
	})
	if err != nil {
		return safeDelivery(err)
	}
	if !ok {
		return badResult()
	}
	return nil
}

// DeleteWebhook disables the webhook without starting polling.
func (c *Client) DeleteWebhook(ctx context.Context, dropPending bool) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	ok, err := c.sdk.DeleteWebhook(ctx, &bot.DeleteWebhookParams{DropPendingUpdates: dropPending})
	if err != nil {
		return safeDelivery(err)
	}
	if !ok {
		return badResult()
	}
	return nil
}

// Validate required fields before the SDK turns omitted/null fields into
// zero values. Accept the SDK's case folding, not alternate field delimiters.
func validWebhookInfoResult(raw jsontext.Value) bool {
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(raw, &fields); err != nil {
		return false
	}
	required := map[string]jsontext.Value{}
	for key, value := range fields {
		switch strings.ToLower(key) {
		case "url", "has_custom_certificate", "pending_update_count":
			name := strings.ToLower(key)
			if _, exists := required[name]; exists {
				return false
			}
			required[name] = value
		}
	}
	var urlValue string
	var certificate bool
	var count int
	return required["url"].Kind() == '"' &&
		json.Unmarshal(required["url"], &urlValue) == nil &&
		(required["has_custom_certificate"].Kind() == 't' || required["has_custom_certificate"].Kind() == 'f') &&
		json.Unmarshal(required["has_custom_certificate"], &certificate) == nil &&
		required["pending_update_count"].Kind() == '0' &&
		json.Unmarshal(required["pending_update_count"], &count) == nil &&
		count >= 0
}

// WebhookInfo returns SDK status metadata. URLs other than this stored bot's
// canonical route and arbitrary upstream diagnostic text are redacted.
func (c *Client) WebhookInfo(ctx context.Context) (*models.WebhookInfo, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	info, err := c.sdk.GetWebhookInfo(ctx)
	if err != nil {
		return nil, safeDelivery(err)
	}
	if info == nil || info.PendingUpdateCount < 0 {
		return nil, badResult()
	}
	if info.URL != "" {
		u, err := url.Parse(info.URL)
		if err != nil || !validWebhookURL(info.URL) || c.botID <= 0 || u.EscapedPath() != webhookPath(c.botID) {
			info.URL = "[redacted]"
		}
	}
	info.LastErrorMessage = ""
	return info, nil
}
