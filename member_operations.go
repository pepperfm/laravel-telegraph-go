package telegraph

import (
	"context"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// SetChatPermissions invokes the native SDK operation for this chat.
func (c ChatClient) SetChatPermissions(ctx context.Context, p bot.SetChatPermissionsParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !c.acceptsChat(p.ChatID) {
		return invalidDelivery()
	}
	p.ChatID = c.chatID
	return deliveredOK(c.client.sdk.SetChatPermissions(ctx, &p))
}

// BanChatMember invokes the native SDK operation for this chat.
func (c ChatClient) BanChatMember(ctx context.Context, p bot.BanChatMemberParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !c.acceptsChat(p.ChatID) || p.UserID <= 0 || p.UntilDate < 0 {
		return invalidDelivery()
	}
	p.ChatID = c.chatID
	return deliveredOK(c.client.sdk.BanChatMember(ctx, &p))
}

// UnbanChatMember invokes the native SDK operation for this chat.
func (c ChatClient) UnbanChatMember(ctx context.Context, p bot.UnbanChatMemberParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !c.acceptsChat(p.ChatID) || p.UserID <= 0 {
		return invalidDelivery()
	}
	p.ChatID = c.chatID
	return deliveredOK(c.client.sdk.UnbanChatMember(ctx, &p))
}

// RestrictChatMember invokes the native SDK operation for this chat.
func (c ChatClient) RestrictChatMember(ctx context.Context, p bot.RestrictChatMemberParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !c.acceptsChat(p.ChatID) || p.UserID <= 0 || p.Permissions == nil || p.UntilDate < 0 {
		return invalidDelivery()
	}
	p.ChatID = c.chatID
	return deliveredOK(c.client.sdk.RestrictChatMember(ctx, &p))
}

// PromoteChatMember grants explicitly enabled administrator rights.
// The pinned SDK cannot encode false rights. CanRestrictMembers must be
// explicitly true because Telegram defaults that right to true in channels.
// This is not a permission replacement or demotion operation.
func (c ChatClient) PromoteChatMember(ctx context.Context, p bot.PromoteChatMemberParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !c.acceptsChat(p.ChatID) || p.UserID <= 0 || !p.CanRestrictMembers {
		return invalidDelivery()
	}
	p.ChatID = c.chatID
	return deliveredOK(c.client.sdk.PromoteChatMember(ctx, &p))
}

// GetChatMemberCount returns the member count reported by Telegram.
func (c ChatClient) GetChatMemberCount(ctx context.Context) (int, error) {
	if err := c.ready(ctx); err != nil {
		return 0, err
	}
	count, err := c.client.sdk.GetChatMemberCount(ctx, &bot.GetChatMemberCountParams{ChatID: c.chatID})
	if err != nil {
		return 0, safeDelivery(err)
	}
	if count < 0 {
		return 0, badResult()
	}
	return count, nil
}

// GetChatMember retrieves membership for an explicit Telegram user ID.
func (c ChatClient) GetChatMember(ctx context.Context, userID int64) (*models.ChatMember, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if userID <= 0 {
		return nil, invalidDelivery()
	}
	member, err := c.client.sdk.GetChatMember(ctx, &bot.GetChatMemberParams{ChatID: c.chatID, UserID: userID})
	if err != nil {
		return nil, safeDelivery(err)
	}
	if user := memberUser(member); user == nil || user.ID != userID {
		return nil, badResult()
	}
	return member, nil
}

// GetChatAdministrators returns native owner/administrator variants.
func (c ChatClient) GetChatAdministrators(ctx context.Context, p bot.GetChatAdministratorsParams) ([]models.ChatMember, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if !c.acceptsChat(p.ChatID) {
		return nil, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.GetChatAdministrators(ctx, &p)
	if err != nil {
		return nil, safeDelivery(err)
	}
	if result == nil {
		return nil, badResult()
	}
	seen := make(map[int64]struct{}, len(result))
	for i := range result {
		m := &result[i]
		user := memberUser(m)
		if user == nil || user.ID <= 0 || (m.Type != models.ChatMemberTypeOwner && m.Type != models.ChatMemberTypeAdministrator) {
			return nil, badResult()
		}
		if _, ok := seen[user.ID]; ok {
			return nil, badResult()
		}
		seen[user.ID] = struct{}{}
	}
	return result, nil
}

func memberUser(m *models.ChatMember) *models.User {
	if m == nil {
		return nil
	}
	switch m.Type {
	case models.ChatMemberTypeOwner:
		if m.Owner != nil {
			return m.Owner.User
		}
	case models.ChatMemberTypeAdministrator:
		if m.Administrator != nil {
			return &m.Administrator.User
		}
	case models.ChatMemberTypeMember:
		if m.Member != nil {
			return m.Member.User
		}
	case models.ChatMemberTypeRestricted:
		if m.Restricted != nil {
			return m.Restricted.User
		}
	case models.ChatMemberTypeLeft:
		if m.Left != nil {
			return m.Left.User
		}
	case models.ChatMemberTypeBanned:
		if m.Banned != nil {
			return m.Banned.User
		}
	}
	return nil
}

// GetUserProfilePhotos retrieves a page of native photo-size variants.
func (c *Client) GetUserProfilePhotos(ctx context.Context, p bot.GetUserProfilePhotosParams) (*models.UserProfilePhotos, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if p.UserID <= 0 || p.Offset < 0 || p.Limit < 0 || p.Limit > 100 {
		return nil, invalidDelivery()
	}
	result, err := c.sdk.GetUserProfilePhotos(ctx, &p)
	if err != nil {
		return nil, safeDelivery(err)
	}
	if result == nil || result.TotalCount < 0 || result.Photos == nil || len(result.Photos) > result.TotalCount ||
		(p.Limit > 0 && len(result.Photos) > p.Limit) {
		return nil, badResult()
	}
	for _, sizes := range result.Photos {
		if len(sizes) == 0 {
			return nil, badResult()
		}
		for _, photo := range sizes {
			if !validFileRef(photo.FileID) || !validFileRef(photo.FileUniqueID) {
				return nil, badResult()
			}
		}
	}
	return result, nil
}

// EditForumTopic invokes the native SDK operation for this chat.
func (c ChatClient) EditForumTopic(ctx context.Context, p bot.EditForumTopicParams) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if !c.acceptsChat(p.ChatID) || p.MessageThreadID <= 0 ||
		!validBoundedText(p.Name, 0, 128) ||
		(p.Name == "" && p.IconCustomEmojiID == "") ||
		(p.IconCustomEmojiID != "" && !validMessageText(p.IconCustomEmojiID)) {
		return invalidDelivery()
	}
	p.ChatID = c.chatID
	return deliveredOK(c.client.sdk.EditForumTopic(ctx, &p))
}

// CloseForumTopic invokes the native SDK operation for this chat.
func (c ChatClient) CloseForumTopic(ctx context.Context, threadID int) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if threadID <= 0 {
		return invalidDelivery()
	}
	p := bot.CloseForumTopicParams{ChatID: c.chatID, MessageThreadID: threadID}
	return deliveredOK(c.client.sdk.CloseForumTopic(ctx, &p))
}

// ReopenForumTopic invokes the native SDK operation for this chat.
func (c ChatClient) ReopenForumTopic(ctx context.Context, threadID int) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if threadID <= 0 {
		return invalidDelivery()
	}
	p := bot.ReopenForumTopicParams{ChatID: c.chatID, MessageThreadID: threadID}
	return deliveredOK(c.client.sdk.ReopenForumTopic(ctx, &p))
}

// DeleteForumTopic invokes the native SDK operation for this chat.
func (c ChatClient) DeleteForumTopic(ctx context.Context, threadID int) error {
	if err := c.ready(ctx); err != nil {
		return err
	}
	if threadID <= 0 {
		return invalidDelivery()
	}
	p := bot.DeleteForumTopicParams{ChatID: c.chatID, MessageThreadID: threadID}
	return deliveredOK(c.client.sdk.DeleteForumTopic(ctx, &p))
}

// CreateForumTopic creates a forum topic and returns its native thread ID.
func (c ChatClient) CreateForumTopic(ctx context.Context, p bot.CreateForumTopicParams) (*models.ForumTopic, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if !c.acceptsChat(p.ChatID) || !validBoundedText(p.Name, 1, 128) || p.IconColor < 0 ||
		(p.IconCustomEmojiID != "" && !validMessageText(p.IconCustomEmojiID)) {
		return nil, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.CreateForumTopic(ctx, &p)
	if err != nil {
		return nil, safeDelivery(err)
	}
	if result == nil || result.MessageThreadID <= 0 || !validBoundedText(result.Name, 1, 128) {
		return nil, badResult()
	}
	return result, nil
}
