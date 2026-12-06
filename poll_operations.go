package telegraph

import (
	"context"
	"slices"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// SendPoll sends a text poll or quiz using native SDK options. Poll media
// is outside the pinned PHP contract and is not accepted by this wrapper.
func (c ChatClient) SendPoll(ctx context.Context, p bot.SendPollParams) (*models.Message, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if !c.validMediaScope(p.ChatID, p.MessageThreadID, 0, p.ReplyMarkup, p.ReplyParameters) || !validPollParams(p) {
		return nil, invalidDelivery()
	}
	p.ChatID = c.chatID
	result, err := c.client.sdk.SendPoll(ctx, &p)
	message, err := deliveredMessage(result, err, c.chatID, p.BusinessConnectionID)
	if err != nil {
		return nil, err
	}
	if !validPollResult(message.Poll, p) {
		return nil, badResult()
	}
	return message, nil
}

func validPollParams(p bot.SendPollParams) bool {
	if !validBoundedText(p.Question, 1, 300) || len(p.Options) < 1 || len(p.Options) > 12 ||
		p.Media != nil || p.ExplanationMedia != nil || p.CloseDate < 0 || p.OpenPeriod < 0 ||
		(p.AllowAddingOptions && (p.IsAnonymous == nil || *p.IsAnonymous)) ||
		(p.CloseDate != 0 && p.OpenPeriod != 0) || (p.OpenPeriod != 0 && (p.OpenPeriod < 5 || p.OpenPeriod > 2628000)) ||
		!validBoundedText(p.Explanation, 0, 200) || !validBoundedText(p.Description, 0, 1024) ||
		strings.Count(p.Explanation, "\n") > 2 {
		return false
	}
	for _, option := range p.Options {
		if !validBoundedText(option.Text, 1, 100) || option.Media != nil {
			return false
		}
	}
	switch p.Type {
	case "", "regular":
		return len(p.CorrectOptionIDs) == 0 && p.Explanation == "" && p.ExplanationParseMode == "" && len(p.ExplanationEntities) == 0
	case "quiz":
		if len(p.CorrectOptionIDs) == 0 || (!p.AllowsMultipleAnswers && len(p.CorrectOptionIDs) != 1) {
			return false
		}
		last := -1
		for _, id := range p.CorrectOptionIDs {
			if id <= last || id >= len(p.Options) {
				return false
			}
			last = id
		}
		return !p.AllowAddingOptions
	default:
		return false
	}
}

// validPollContent checks the shared essential native poll payload, independent
// of the options supplied when sending or the origin of an incoming update.
func validPollContent(poll *models.Poll) bool {
	if poll == nil || !validMessageText(poll.ID) || !validBoundedText(poll.Question, 1, 300) ||
		len(poll.Options) == 0 || poll.TotalVoterCount < 0 ||
		(poll.Type != "regular" && poll.Type != "quiz") {
		return false
	}
	for _, option := range poll.Options {
		if !validBoundedText(option.Text, 1, 100) || option.VoterCount < 0 {
			return false
		}
	}
	return true
}

func validPollResult(poll *models.Poll, p bot.SendPollParams) bool {
	if !validPollContent(poll) || len(poll.Options) != len(p.Options) || poll.IsClosed != p.IsClosed ||
		poll.AllowsMultipleAnswers != p.AllowsMultipleAnswers {
		return false
	}
	kind := p.Type
	if kind == "" {
		kind = "regular"
	}
	anonymous := true
	if p.IsAnonymous != nil {
		anonymous = *p.IsAnonymous
	}
	if poll.Type != kind || poll.IsAnonymous != anonymous ||
		(p.QuestionParseMode == "" && poll.Question != p.Question) ||
		(p.DescriptionParseMode == "" && poll.Description != p.Description) ||
		(p.ExplanationParseMode == "" && poll.Explanation != p.Explanation) {
		return false
	}
	if kind == "quiz" && !slices.Equal(poll.CorrectOptionIDs, p.CorrectOptionIDs) {
		return false
	}
	if kind == "regular" && len(poll.CorrectOptionIDs) != 0 {
		return false
	}
	for i, option := range poll.Options {
		// With a parse mode, Telegram returns parsed text rather than markup.
		// Explicit entities do not change the supplied text.
		requested := p.Options[i]
		if requested.TextParseMode == "" && option.Text != requested.Text {
			return false
		}
	}
	return true
}
