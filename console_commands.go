package telegraph

import (
	"context"
	"errors"
	"flag"
	"net/http"
	"os"
	"regexp"
	"strconv"

	"go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/db"
)

// ConsoleCommands returns five opt-in Laravel commands. Register them in
// Options.Commands or Registrar.Commands. A nil transport uses the default
// Telegram transport; custom transports are trusted application code.
func ConsoleCommands(transport http.RoundTripper) []laravel.Command {
	return []laravel.Command{
		&telegraphCommand{operation: "new-bot", description: "Create or find a stored Telegram bot", transport: transport},
		&telegraphCommand{operation: "new-chat", description: "Create or find an associated Telegram chat", transport: transport},
		&telegraphCommand{operation: "set-webhook", description: "Register a bot's canonical webhook", transport: transport},
		&telegraphCommand{operation: "unset-webhook", description: "Remove a bot's webhook", transport: transport},
		&telegraphCommand{operation: "debug-webhook", description: "Show safe webhook status metadata", transport: transport},
	}
}

type telegraphCommand struct {
	operation, description          string
	transport                       http.RoundTripper
	botID                           string
	botIDSet                        bool
	chatID, name, target, secretEnv string
	dropPending                     bool
	maxConnections                  int
}

func (c *telegraphCommand) Name() string        { return "telegraph:" + c.operation }
func (c *telegraphCommand) Description() string { return c.description }

func (c *telegraphCommand) Flags(flags *flag.FlagSet) {
	if c.operation != "new-bot" {
		flags.Func("bot", "Stored positive decimal bot ID", func(value string) error {
			c.botID = value
			c.botIDSet = true
			return nil
		})
	}
	switch c.operation {
	case "new-bot":
		flags.StringVar(&c.secretEnv, "token-env", "", "Name of environment variable holding bot token")
		flags.StringVar(&c.name, "name", "", "Optional bot name")
	case "new-chat":
		flags.StringVar(&c.chatID, "chat", "", "Numeric Telegram chat ID")
		flags.StringVar(&c.name, "name", "", "Optional chat name")
	case "set-webhook":
		flags.StringVar(&c.target, "url", "", "Canonical HTTPS webhook URL")
		flags.StringVar(&c.secretEnv, "secret-env", "", "Name of environment variable holding webhook secret")
		flags.IntVar(&c.maxConnections, "max-connections", 40, "Maximum simultaneous webhook connections")
		flags.BoolVar(&c.dropPending, "drop-pending-updates", false, "Explicitly discard pending updates")
	case "unset-webhook":
		flags.BoolVar(&c.dropPending, "drop-pending-updates", false, "Explicitly discard pending updates")
	case "debug-webhook":
	}
}

func (c *telegraphCommand) Run(ctx context.Context, out *console.Console) error {
	if ctx == nil || out == nil {
		return invalidDelivery()
	}
	if err := ctx.Err(); err != nil {
		return canceledDelivery(err, false)
	}
	switch c.operation {
	case "new-bot":
		return c.createBot(ctx, out)
	case "new-chat":
		return c.createChat(ctx, out)
	case "set-webhook", "unset-webhook", "debug-webhook":
		return c.webhook(ctx, out)
	default:
		return invalidDelivery()
	}
}

var consoleEnvName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

func consoleInput(ctx context.Context, out *console.Console, value, question string, secret bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", canceledDelivery(err, false)
	}
	if value != "" {
		if !secret {
			return value, nil
		}
		if !consoleEnvName.MatchString(value) {
			return "", invalidDelivery()
		}
		s, ok := os.LookupEnv(value)
		if !ok || s == "" {
			return "", invalidDelivery()
		}
		return s, nil
	}
	if out.Input == nil {
		return "", invalidDelivery()
	}
	var answer string
	var err error
	if secret {
		answer, err = out.Secret(ctx, question)
	} else {
		answer, err = out.Ask(ctx, question)
	}
	// Native prompt errors may contain the supplied answer.
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return "", canceledDelivery(err, false)
		}
		return "", invalidDelivery()
	}
	if err := ctx.Err(); err != nil {
		return "", canceledDelivery(err, false)
	}
	if answer == "" {
		return "", invalidDelivery()
	}
	return answer, nil
}

func (c *telegraphCommand) storedBotID(ctx context.Context, out *console.Console) (int64, error) {
	value := c.botID
	if !c.botIDSet {
		var err error
		value, err = consoleInput(ctx, out, "", "Stored bot ID", false)
		if err != nil {
			return 0, err
		}
	}
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != value {
		return 0, invalidDelivery()
	}
	return id, nil
}

func optionalConsoleName(name string) *string {
	if name == "" {
		return nil
	}
	return &name
}

func (c *telegraphCommand) createBot(ctx context.Context, out *console.Console) error {
	token, err := consoleInput(ctx, out, c.secretEnv, "Bot token", true)
	if err != nil {
		return err
	}
	name := optionalConsoleName(c.name)
	if len(token) > 255 || !tokenPattern.MatchString(token) || !validName(name) {
		return invalidDelivery()
	}
	store, err := NewStore(ctx, db.From(ctx))
	if err != nil {
		return err
	}
	b, created, err := store.FirstOrCreateBot(ctx, token, name)
	if err != nil {
		return err
	}
	out.Linef("bot_id: %d", b.ID)
	out.Linef("created: %t", created)
	return nil
}

func (c *telegraphCommand) createChat(ctx context.Context, out *console.Console) error {
	id, err := c.storedBotID(ctx, out)
	if err != nil {
		return err
	}
	chatID, err := consoleInput(ctx, out, c.chatID, "Telegram chat ID", false)
	if err != nil {
		return err
	}
	name := optionalConsoleName(c.name)
	if !validNumericChatID(chatID) || !validName(name) {
		return invalidDelivery()
	}
	store, err := NewStore(ctx, db.From(ctx))
	if err != nil {
		return err
	}
	if _, err := store.FindBot(ctx, id); err != nil {
		return err
	}
	chat, created, err := store.FirstOrCreateChat(ctx, id, chatID, name)
	if err != nil {
		return err
	}
	out.Linef("chat_id: %d", chat.ID)
	out.Linef("created: %t", created)
	return nil
}

func (c *telegraphCommand) webhook(ctx context.Context, out *console.Console) error {
	id, err := c.storedBotID(ctx, out)
	if err != nil {
		return err
	}
	var target, secret string
	if c.operation == "set-webhook" {
		target, err = consoleInput(ctx, out, c.target, "Canonical HTTPS webhook URL", false)
		if err != nil {
			return err
		}
		secret, err = consoleInput(ctx, out, c.secretEnv, "Webhook secret", true)
		if err != nil {
			return err
		}
		if !validWebhookURL(target) || !validWebhookSecret(secret) || c.maxConnections < 1 || c.maxConnections > 100 {
			return invalidDelivery()
		}
	}
	store, err := NewStore(ctx, db.From(ctx))
	if err != nil {
		return err
	}
	b, err := store.FindBot(ctx, id)
	if err != nil {
		return err
	}
	client, err := clientWithTransport(b, DefaultTimeout, c.transport)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	switch c.operation {
	case "set-webhook":
		if err := client.RegisterWebhookWithOptions(ctx, target, secret, WebhookRegistrationOptions{MaxConnections: c.maxConnections, DropPendingUpdates: c.dropPending}); err != nil {
			return err
		}
		out.Line("webhook: registered")
	case "unset-webhook":
		if err := client.DeleteWebhook(ctx, c.dropPending); err != nil {
			return err
		}
		out.Line("webhook: removed")
	case "debug-webhook":
		info, err := client.WebhookInfo(ctx)
		if err != nil {
			return err
		}
		// Do not print URLs, IP addresses, or arbitrary upstream diagnostics.
		out.Linef("configured: %t", info.URL != "")
		out.Linef("pending_update_count: %d", info.PendingUpdateCount)
		out.Linef("has_custom_certificate: %t", info.HasCustomCertificate)
		out.Linef("max_connections: %d", info.MaxConnections)
	}
	return nil
}
