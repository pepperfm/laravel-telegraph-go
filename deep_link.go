package telegraph

import (
	"net/url"
	"regexp"
)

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
