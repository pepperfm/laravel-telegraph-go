package telegraph

import (
	"context"
	"net/url"
	"regexp"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// GetMe retrieves Telegram's bot identity without altering the stored Bot model.
func (c *Client) GetMe(ctx context.Context) (*models.BotFullInfo, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	result, err := c.sdk.GetMe(ctx)
	if err != nil {
		return nil, safeDelivery(err)
	}
	if result == nil || result.ID <= 0 || result.ID != c.sdk.ID() || !result.IsBot || !validMessageText(result.FirstName) {
		return nil, badResult()
	}
	return result, nil
}

func validCommandName(s string) bool {
	if len(s) < 1 || len(s) > 32 {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' {
			return false
		}
	}
	return true
}

func validCommands(commands []models.BotCommand) bool {
	if len(commands) > 100 {
		return false
	}
	seen := make(map[string]struct{}, len(commands))
	for _, command := range commands {
		if !validCommandName(command.Command) || !validBoundedText(command.Description, 1, 256) {
			return false
		}
		if _, ok := seen[command.Command]; ok {
			return false
		}
		seen[command.Command] = struct{}{}
	}
	return true
}

func validCommandScope(scope models.BotCommandScope, language string) bool {
	if language != "" && (len(language) != 2 || language[0] < 'a' || language[0] > 'z' || language[1] < 'a' || language[1] > 'z') {
		return false
	}
	if scope == nil {
		return true
	}
	if nilIO(scope) {
		return false
	}
	switch s := scope.(type) {
	case *models.BotCommandScopeDefault, *models.BotCommandScopeAllPrivateChats, *models.BotCommandScopeAllGroupChats, *models.BotCommandScopeAllChatAdministrators:
		return true
	case *models.BotCommandScopeChat:
		_, ok := telegramChatID(s.ChatID)
		return ok
	case *models.BotCommandScopeChatAdministrators:
		_, ok := telegramChatID(s.ChatID)
		return ok
	case *models.BotCommandScopeChatMember:
		_, ok := telegramChatID(s.ChatID)
		return ok && s.UserID > 0
	default:
		return false
	}
}

// SetMyCommands replaces the commands in the explicit scope/language.
// A nil Commands slice is rejected; use an explicit empty slice or DeleteMyCommands to clear.
func (c *Client) SetMyCommands(ctx context.Context, p bot.SetMyCommandsParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if p.Commands == nil || !validCommandScope(p.Scope, p.LanguageCode) || !validCommands(p.Commands) {
		return invalidDelivery()
	}
	return deliveredOK(c.sdk.SetMyCommands(ctx, &p))
}

// GetMyCommands lists the commands in the explicit scope/language.
func (c *Client) GetMyCommands(ctx context.Context, p bot.GetMyCommandsParams) ([]models.BotCommand, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if !validCommandScope(p.Scope, p.LanguageCode) {
		return nil, invalidDelivery()
	}
	result, err := c.sdk.GetMyCommands(ctx, &p)
	if err != nil {
		return nil, safeDelivery(err)
	}
	if result == nil || !validCommands(result) {
		return nil, badResult()
	}
	return result, nil
}

// DeleteMyCommands deletes commands in the explicit scope/language.
func (c *Client) DeleteMyCommands(ctx context.Context, p bot.DeleteMyCommandsParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !validCommandScope(p.Scope, p.LanguageCode) {
		return invalidDelivery()
	}
	return deliveredOK(c.sdk.DeleteMyCommands(ctx, &p))
}

var startPayloadPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// StartLink builds a private-chat bot deep link. Payload is an opaque,
// already encoded Telegram start parameter, not an application credential.
// An empty payload produces the bot's ordinary link.
func StartLink(username, payload string) (string, error) {
	if !usernamePattern.MatchString(username) || (payload != "" && !startPayloadPattern.MatchString(payload)) {
		return "", ErrInvalidInput
	}
	u := url.URL{Scheme: "https", Host: "t.me", Path: "/" + username}
	if payload != "" {
		u.RawQuery = url.Values{"start": {payload}}.Encode()
	}
	return u.String(), nil
}
