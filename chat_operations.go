package telegraph

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// SendChatAction invokes the native SDK operation for this chat.
func (c ChatClient) SendChatAction(ctx context.Context, p bot.SendChatActionParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !c.acceptsChat(p.ChatID) || p.MessageThreadID < 0 || !validChatAction(p.Action) {
		return invalidDelivery()
	}
	p.ChatID = c.chatID
	return deliveredOK(c.client.sdk.SendChatAction(ctx, &p))
}

// SetChatTitle invokes the native SDK operation for this chat.
func (c ChatClient) SetChatTitle(ctx context.Context, p bot.SetChatTitleParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !c.acceptsChat(p.ChatID) || !validBoundedText(p.Title, 1, 128) {
		return invalidDelivery()
	}
	p.ChatID = c.chatID
	return deliveredOK(c.client.sdk.SetChatTitle(ctx, &p))
}

// SetChatDescription invokes the native SDK operation for this chat.
func (c ChatClient) SetChatDescription(ctx context.Context, p bot.SetChatDescriptionParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !c.acceptsChat(p.ChatID) || !validBoundedText(p.Description, 0, 255) {
		return invalidDelivery()
	}
	p.ChatID = c.chatID
	return deliveredOK(c.client.sdk.SetChatDescription(ctx, &p))
}

// DeleteChatPhoto invokes the native SDK operation for this chat.
func (c ChatClient) DeleteChatPhoto(ctx context.Context) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	p := bot.DeleteChatPhotoParams{ChatID: c.chatID}
	return deliveredOK(c.client.sdk.DeleteChatPhoto(ctx, &p))
}

// LeaveChat invokes the native SDK operation for this chat.
func (c ChatClient) LeaveChat(ctx context.Context) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	p := bot.LeaveChatParams{ChatID: c.chatID}
	return deliveredOK(c.client.sdk.LeaveChat(ctx, &p))
}

// ApproveChatJoinRequest invokes the native SDK operation for this chat.
func (c ChatClient) ApproveChatJoinRequest(ctx context.Context, userID int64) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if userID <= 0 {
		return invalidDelivery()
	}
	p := bot.ApproveChatJoinRequestParams{ChatID: c.chatID, UserID: userID}
	return deliveredOK(c.client.sdk.ApproveChatJoinRequest(ctx, &p))
}

// DeclineChatJoinRequest invokes the native SDK operation for this chat.
func (c ChatClient) DeclineChatJoinRequest(ctx context.Context, userID int64) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if userID <= 0 {
		return invalidDelivery()
	}
	p := bot.DeclineChatJoinRequestParams{ChatID: c.chatID, UserID: userID}
	return deliveredOK(c.client.sdk.DeclineChatJoinRequest(ctx, &p))
}

func validBoundedText(s string, minLen, maxLen int) bool {
	n := utf8.RuneCountInString(s)
	return n >= minLen && n <= maxLen && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

func validChatAction(a models.ChatAction) bool {
	switch a {
	case models.ChatActionTyping, models.ChatActionUploadPhoto, models.ChatActionRecordVideo,
		models.ChatActionUploadVideo, models.ChatActionRecordVoice, models.ChatActionUploadVoice,
		models.ChatActionUploadDocument, models.ChatActionChooseSticker, models.ChatActionFindLocation,
		models.ChatActionRecordVideoNote, models.ChatActionUploadVideoNote:
		return true
	default:
		return false
	}
}

// SetChatPhoto uploads a new chat photo. Telegram does not accept a file ID or URL.
func (c ChatClient) SetChatPhoto(ctx context.Context, p bot.SetChatPhotoParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	upload, ok := p.Photo.(*models.InputFileUpload)
	if !c.acceptsChat(p.ChatID) || !ok || upload == nil {
		return invalidDelivery()
	}
	ctx, cancel := c.client.mediaContext(ctx)
	defer cancel()
	budget := newUploadBudget(ctx)
	budget.remaining = 10 << 20
	var err error
	p.Photo, err = budget.inputFile(p.Photo, true, false, false)
	if err != nil {
		return err
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.SetChatPhoto(ctx, &p)
	if err != nil {
		return budget.delivery(err)
	}
	return deliveredOK(result, nil)
}

// SetMessageReaction changes the reactions on a message. An empty non-nil
// slice removes reactions. Telegram does not allow bots to set paid reactions.
func (c ChatClient) SetMessageReaction(ctx context.Context, p bot.SetMessageReactionParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !c.acceptsChat(p.ChatID) || p.MessageID <= 0 || len(p.Reaction) > 1 {
		return invalidDelivery()
	}
	if p.Reaction == nil {
		p.Reaction = []models.ReactionType{}
	}
	for _, reaction := range p.Reaction {
		switch reaction.Type {
		case models.ReactionTypeTypeEmoji:
			if reaction.ReactionTypeEmoji == nil || !validMessageText(reaction.ReactionTypeEmoji.Emoji) {
				return invalidDelivery()
			}
		case models.ReactionTypeTypeCustomEmoji:
			if reaction.ReactionTypeCustomEmoji == nil || !validMessageText(reaction.ReactionTypeCustomEmoji.CustomEmojiID) {
				return invalidDelivery()
			}
		case models.ReactionTypeTypePaid:
			return invalidDelivery()
		default:
			return invalidDelivery()
		}
	}
	p.ChatID = c.chatID
	return deliveredOK(c.client.sdk.SetMessageReaction(ctx, &p))
}

// GetChat returns native chat details without modifying stored chat data.
func (c ChatClient) GetChat(ctx context.Context) (*models.ChatFullInfo, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	result, err := c.client.sdk.GetChat(ctx, &bot.GetChatParams{ChatID: c.chatID})
	if err != nil {
		return nil, safeDelivery(err)
	}
	if result == nil || result.ID == 0 || !validChatType(result.Type) {
		return nil, badResult()
	}
	if id, err := strconv.ParseInt(c.chatID, 10, 64); err == nil && id != result.ID {
		return nil, badResult()
	}
	return result, nil
}

func validChatType(kind models.ChatType) bool {
	switch kind {
	case models.ChatTypePrivate, models.ChatTypeGroup, models.ChatTypeSupergroup, models.ChatTypeChannel:
		return true
	default:
		return false
	}
}

func validHTTPSLink(s string) bool {
	if !validMessageText(s) {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

func validInviteOptions(name string, expire, limit int, join bool) bool {
	return validBoundedText(name, 0, 32) && expire >= 0 && limit >= 0 && limit <= 99999 && (!join || limit == 0)
}

func (c ChatClient) inviteResult(result *models.ChatInviteLink, err error, wantLink string, revoked bool) (*models.ChatInviteLink, error) {
	if err != nil {
		return nil, safeDelivery(err)
	}
	if result == nil || !validHTTPSLink(result.InviteLink) || result.Creator.ID <= 0 || result.Creator.ID != c.client.sdk.ID() ||
		!result.Creator.IsBot || !validInviteOptions(result.Name, result.ExpireDate, result.MemberLimit, result.CreatesJoinRequest) ||
		result.IsRevoked != revoked || (wantLink != "" && wantLink != result.InviteLink) {
		return nil, badResult()
	}
	return result, nil
}

// ExportChatInviteLink replaces the primary invite link for this bot.
func (c ChatClient) ExportChatInviteLink(ctx context.Context) (string, error) {
	if err := c.ready(ctx); err != nil {
		return "", err
	}
	result, err := c.client.sdk.ExportChatInviteLink(ctx, &bot.ExportChatInviteLinkParams{ChatID: c.chatID})
	if err != nil {
		return "", safeDelivery(err)
	}
	if !validHTTPSLink(result) {
		return "", badResult()
	}
	return result, nil
}

// CreateChatInviteLink creates an additional link with native SDK options.
func (c ChatClient) CreateChatInviteLink(ctx context.Context, p bot.CreateChatInviteLinkParams) (*models.ChatInviteLink, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if !c.acceptsChat(p.ChatID) || !validInviteOptions(p.Name, p.ExpireDate, p.MemberLimit, p.CreatesJoinRequest) {
		return nil, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.CreateChatInviteLink(ctx, &p)
	link, err := c.inviteResult(result, err, "", false)
	if err != nil {
		return nil, err
	}
	// Creation uses Telegram defaults for omitted values.
	if link.IsPrimary || link.Name != p.Name || link.ExpireDate != p.ExpireDate ||
		link.MemberLimit != p.MemberLimit || link.CreatesJoinRequest != p.CreatesJoinRequest {
		return nil, badResult()
	}
	return link, nil
}

// EditChatInviteLink edits a non-primary link. Zero values omitted by the SDK
// cannot explicitly reset existing settings; see docs/administration.md.
func (c ChatClient) EditChatInviteLink(ctx context.Context, p bot.EditChatInviteLinkParams) (*models.ChatInviteLink, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if !c.acceptsChat(p.ChatID) || !validHTTPSLink(p.InviteLink) || !validInviteOptions(p.Name, p.ExpireDate, p.MemberLimit, p.CreatesJoinRequest) {
		return nil, invalidDelivery()
	}
	if p.Name == "" && p.ExpireDate == 0 && p.MemberLimit == 0 && !p.CreatesJoinRequest {
		return nil, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.EditChatInviteLink(ctx, &p)
	link, err := c.inviteResult(result, err, p.InviteLink, false)
	if err != nil {
		return nil, err
	}
	// The pinned SDK omits zero values on edit. Only compare fields it sends.
	if link.IsPrimary || (p.Name != "" && link.Name != p.Name) ||
		(p.ExpireDate != 0 && link.ExpireDate != p.ExpireDate) ||
		(p.MemberLimit != 0 && (link.MemberLimit != p.MemberLimit || link.CreatesJoinRequest)) ||
		(p.CreatesJoinRequest && !link.CreatesJoinRequest) {
		return nil, badResult()
	}
	return link, nil
}

// RevokeChatInviteLink revokes an explicitly specified invite link.
func (c ChatClient) RevokeChatInviteLink(ctx context.Context, link string) (*models.ChatInviteLink, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if !validHTTPSLink(link) {
		return nil, invalidDelivery()
	}
	result, err := c.client.sdk.RevokeChatInviteLink(ctx, &bot.RevokeChatInviteLinkParams{ChatID: c.chatID, InviteLink: link})
	return c.inviteResult(result, err, link, true)
}

func menuInput(m models.InputMenuButton) (models.InputMenuButton, bool) {
	if nilIO(m) {
		return nil, false
	}
	switch v := m.(type) {
	case models.MenuButtonCommands:
		if v.Type != "" && v.Type != models.MenuButtonTypeCommands {
			return nil, false
		}
		v.Type = models.MenuButtonTypeCommands
		return v, true
	case *models.MenuButtonCommands:
		return menuInput(*v)
	case models.MenuButtonDefault:
		if v.Type != "" && v.Type != models.MenuButtonTypeDefault {
			return nil, false
		}
		v.Type = models.MenuButtonTypeDefault
		return v, true
	case *models.MenuButtonDefault:
		return menuInput(*v)
	case models.MenuButtonWebApp:
		if (v.Type != "" && v.Type != models.MenuButtonTypeWebApp) || !validMessageText(v.Text) || !validHTTPSLink(v.WebApp.URL) {
			return nil, false
		}
		v.Type = models.MenuButtonTypeWebApp
		return v, true
	case *models.MenuButtonWebApp:
		return menuInput(*v)
	default:
		return nil, false
	}
}

func validMenuResult(m models.MenuButton) bool {
	switch m.Type {
	case models.MenuButtonTypeCommands:
		return m.Commands != nil
	case models.MenuButtonTypeDefault:
		return m.Default != nil
	case models.MenuButtonTypeWebApp:
		_, ok := menuInput(m.WebApp)
		return ok
	default:
		return false
	}
}

func privateChatTarget(id string) bool {
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n > 0
}

// SetChatMenuButton changes the menu of a particular private chat.
func (c ChatClient) SetChatMenuButton(ctx context.Context, p bot.SetChatMenuButtonParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !c.acceptsChat(p.ChatID) || !privateChatTarget(c.chatID) {
		return invalidDelivery()
	}
	p.ChatID = c.chatID
	return c.client.SetChatMenuButton(ctx, p)
}

// SetChatMenuButton changes the default menu if ChatID is omitted, or the
// menu of the explicit private chat. It does not update stored chat data.
func (c *Client) SetChatMenuButton(ctx context.Context, p bot.SetChatMenuButtonParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if p.ChatID != nil {
		id, ok := telegramChatID(p.ChatID)
		if !ok || !privateChatTarget(id) {
			return invalidDelivery()
		}
	}
	button, ok := menuInput(p.MenuButton)
	if !ok {
		return invalidDelivery()
	}
	p.MenuButton = button
	return deliveredOK(c.sdk.SetChatMenuButton(ctx, &p))
}

// GetChatMenuButton retrieves the current menu for a private chat.
func (c ChatClient) GetChatMenuButton(ctx context.Context) (models.MenuButton, error) {
	if err := c.ready(ctx); err != nil {
		return models.MenuButton{}, err
	}
	if !privateChatTarget(c.chatID) {
		return models.MenuButton{}, invalidDelivery()
	}
	result, err := c.client.sdk.GetChatMenuButton(ctx, &bot.GetChatMenuButtonParams{ChatID: c.chatID})
	if err != nil {
		return models.MenuButton{}, safeDelivery(err)
	}
	if !validMenuResult(result) {
		return models.MenuButton{}, badResult()
	}
	return result, nil
}
