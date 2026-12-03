package telegraph

import (
	"context"
	"net"
	"net/http"
	"regexp"
	"time"

	"github.com/go-telegram/bot"
)

// Client is an immutable bot-scoped SDK client. It makes no requests during
// construction. Share it across sends; use a different instance for each bot.
type Client struct {
	sdk   *bot.Bot
	http  *http.Client
	botID int64
}

const telegramEndpoint = "https://api.telegram.org"
const DefaultTimeout = 15 * time.Second

var tokenPattern = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)

// NewClient uses the official Telegram endpoint and the supplied bot token.
// A zero timeout selects DefaultTimeout. No environment proxy is used.
func NewClient(b Bot, timeout time.Duration) (*Client, error) {
	if timeout == 0 {
		timeout = DefaultTimeout
	}
	if timeout < 0 {
		return nil, invalidDelivery()
	}
	transport := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout: timeout, IdleConnTimeout: 90 * time.Second,
		MaxIdleConns: 32, MaxIdleConnsPerHost: 8,
	}
	return newClient(b, telegramEndpoint, transport, timeout)
}

// Transport injection remains private until the public fake API is defined.
func newClient(b Bot, endpoint string, transport http.RoundTripper, timeout time.Duration) (*Client, error) {
	if b.ID < 0 || len(b.Token) > 255 || !tokenPattern.MatchString(b.Token) || timeout <= 0 || transport == nil {
		return nil, invalidDelivery()
	}
	hc := &http.Client{Transport: &checkedHTTP{transport: transport}, Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	sdk, err := bot.New(b.Token, bot.WithSkipGetMe(), bot.WithServerURL(endpoint),
		bot.WithHTTPClient(timeout, hc), bot.WithErrorsHandler(func(error) {}))
	if err != nil {
		return nil, invalidDelivery()
	}
	return &Client{sdk: sdk, botID: b.ID, http: hc}, nil
}

// String prevents formatting from exposing credentials held by the SDK.
func (*Client) String() string { return "telegraph.Client{redacted}" }

// GoString prevents Go-syntax formatting from exposing credentials.
func (c *Client) GoString() string { return c.String() }

func (c *Client) ready(ctx context.Context) error {
	if c == nil || c.sdk == nil || ctx == nil {
		return invalidDelivery()
	}
	if err := ctx.Err(); err != nil {
		return canceledDelivery(err, false)
	}
	return nil
}

// CloseIdleConnections releases idle connections without interrupting active
// requests. Reuse a client for multiple calls and close idle connections
// when the client is no longer needed.
func (c *Client) CloseIdleConnections() {
	if c != nil && c.http != nil {
		c.http.CloseIdleConnections()
	}
}
