package telegraph

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// Client is an immutable bot-scoped SDK client. It makes no requests during
// construction. Share it across sends; use a different instance for each bot.
type Client struct {
	sdk            *bot.Bot
	http           *http.Client
	fileHTTP       *http.Client
	endpoint       string
	filesEndpoint  string
	botID          int64
	allowedUpdates bot.AllowedUpdates
	polling        *pollingState
}

const telegramEndpoint = "https://api.telegram.org"

// DefaultTimeout bounds each outgoing Telegram API request.
const DefaultTimeout = 15 * time.Second

// DefaultPollTimeout is the SDK polling budget; Telegram waits one second less.
const DefaultPollTimeout = 30 * time.Second

var tokenPattern = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)

// NewClient uses the official Telegram endpoint and the supplied bot token.
// A zero timeout selects DefaultTimeout. No environment proxy is used.
func NewClient(b Bot, timeout time.Duration) (*Client, error) {
	return clientWithTransport(b, timeout, nil)
}

// NewClientWithTransport uses a caller-supplied transport with the official
// Telegram endpoint. The caller owns its configuration and concurrency safety.
// This also allows fully offline tests without replacing SDK serialization.
func NewClientWithTransport(b Bot, timeout time.Duration, transport http.RoundTripper) (*Client, error) {
	if transport == nil {
		return nil, invalidDelivery()
	}
	return clientWithTransport(b, timeout, transport)
}

func clientWithTransport(b Bot, timeout time.Duration, transport http.RoundTripper) (*Client, error) {
	return NewClientWithOptions(b, ClientOptions{Timeout: timeout, Transport: transport})
}

func newClient(b Bot, endpoint string, transport http.RoundTripper, timeout time.Duration) (*Client, error) {
	return NewClientWithOptions(b, ClientOptions{Endpoint: endpoint, Transport: transport, Timeout: timeout})
}

// NewClientWithOptions constructs a client without making network requests.
// Diagnostics runs synchronously for API exchanges and must be concurrency-safe.
func NewClientWithOptions(b Bot, options ClientOptions) (*Client, error) {
	options, proxy, err := options.normalized()
	if err != nil {
		return nil, err
	}
	return newConfiguredClient(b, options, proxy)
}

func newConfiguredClient(b Bot, options ClientOptions, proxy *url.URL) (*Client, error) {
	if b.ID < 0 || len(b.Token) > 255 || !tokenPattern.MatchString(b.Token) {
		return nil, invalidDelivery()
	}
	timeout := options.Timeout
	transport := options.Transport
	if transport == nil {
		connectTimeout := options.ConnectTimeout
		if connectTimeout == 0 {
			connectTimeout = timeout
		}
		direct := &http.Transport{
			DialContext:         (&net.Dialer{Timeout: connectTimeout, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout: connectTimeout, IdleConnTimeout: 90 * time.Second,
			MaxIdleConns: 32, MaxIdleConnsPerHost: 8,
		}
		if proxy != nil {
			direct.Proxy = http.ProxyURL(proxy)
		}
		transport = direct
	}
	hc := &http.Client{Transport: &checkedHTTP{transport: transport, diagnostics: options.Diagnostics, apiTimeout: timeout, pollingTimeout: options.PollTimeout + time.Second}, Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	sdkHTTP := &http.Client{Transport: hc.Transport, Timeout: max(timeout, options.PollTimeout+time.Second), CheckRedirect: hc.CheckRedirect}
	polling := &pollingState{}
	sdk, err := bot.New(b.Token, bot.WithSkipGetMe(), bot.WithServerURL(options.Endpoint),
		bot.WithHTTPClient(options.PollTimeout, sdkHTTP), bot.WithAllowedUpdates(options.AllowedUpdates), bot.WithInitialOffset(options.LastUpdateID),
		bot.WithWorkers(1), bot.WithNotAsyncHandlers(), bot.WithDefaultHandler(polling.handle), bot.WithErrorsHandler(polling.report))
	if err != nil {
		return nil, invalidDelivery()
	}
	// Binary file GETs share the same underlying connection pool but not the
	// JSON envelope validator. Both clients forbid redirects.
	files := &http.Client{Transport: hc.Transport, Timeout: timeout, CheckRedirect: hc.CheckRedirect}
	return &Client{sdk: sdk, botID: b.ID, http: hc, fileHTTP: files, endpoint: options.Endpoint, filesEndpoint: options.FilesEndpoint, allowedUpdates: options.AllowedUpdates, polling: polling}, nil
}

// Initialize explicitly verifies the token with GetMe using the caller's context
// and configured timeout. It returns Telegram's bot identity without starting
// a webhook or polling. The Telegram user ID is distinct from the stored Bot.ID.
func (c *Client) Initialize(ctx context.Context) (*models.BotFullInfo, error) {
	return c.GetMe(ctx)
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

// ClientOptions configures a bot-scoped client. Construction snapshots
// AllowedUpdates. A caller-supplied Transport remains caller-owned and must
// be concurrency-safe; it cannot be combined with ProxyURL or ConnectTimeout.
type ClientOptions struct {
	// Endpoint is the trusted Bot API base; empty uses the official endpoint.
	Endpoint string `json:"-"`
	// FilesEndpoint defaults to Endpoint; it is a separate trusted file API base.
	FilesEndpoint  string `json:"-"`
	ProxyURL       string `json:"-"`
	Timeout        time.Duration
	ConnectTimeout time.Duration
	// PollTimeout is the SDK polling budget; zero selects DefaultPollTimeout; nonzero values must be at least two seconds.
	PollTimeout time.Duration
	// LastUpdateID is the last acknowledged update; the SDK starts at ID+1.
	LastUpdateID   int64
	AllowedUpdates bot.AllowedUpdates
	Transport      http.RoundTripper      `json:"-"`
	Diagnostics    func(ClientDiagnostic) `json:"-"`
}

// String omits operator configuration and credentials.
func (ClientOptions) String() string { return "telegraph.ClientOptions{redacted}" }

// GoString omits operator configuration and credentials.
func (o ClientOptions) GoString() string { return o.String() }

// ClientDiagnostic reports the result of HTTP and API-envelope checks. Kind is
// empty on success. It carries no URL, headers, payload, or upstream error.
type ClientDiagnostic struct {
	HTTPStatus int
	Kind       ErrorKind
	APICode    int
}

var endpointPathPattern = regexp.MustCompile(`^(/[A-Za-z0-9._~-]+)*/?$`)
var updateNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

func validAllowedUpdates(updates []string) bool {
	seen := make(map[string]struct{}, len(updates))
	for _, name := range updates {
		if !updateNamePattern.MatchString(name) {
			return false
		}
		if _, ok := seen[name]; ok {
			return false
		}
		seen[name] = struct{}{}
	}
	return true
}

func parseClientURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.Opaque != "" || u.RawQuery != "" ||
		u.ForceQuery || strings.Contains(raw, "#") || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, false
	}
	return u, true
}

func clientEndpoint(raw string) (string, bool) {
	if raw == "" {
		return telegramEndpoint, true
	}
	u, ok := parseClientURL(raw)
	if !ok || u.User != nil || u.RawPath != "" || !endpointPathPattern.MatchString(u.Path) {
		return "", false
	}
	if u.Scheme == "http" {
		ip, err := netip.ParseAddr(u.Hostname())
		if err != nil || !ip.IsLoopback() || ip.Zone() != "" {
			return "", false
		}
	}
	for part := range strings.SplitSeq(u.Path, "/") {
		if part == "." || part == ".." {
			return "", false
		}
	}
	return strings.TrimSuffix(u.String(), "/"), true
}

func (o ClientOptions) normalized() (ClientOptions, *url.URL, error) {
	endpoint, ok := clientEndpoint(o.Endpoint)
	filesEndpoint := endpoint
	filesOK := true
	if o.FilesEndpoint != "" {
		filesEndpoint, filesOK = clientEndpoint(o.FilesEndpoint)
	}
	if !ok || !filesOK || o.LastUpdateID < 0 || o.LastUpdateID == 1<<63-1 || o.Timeout < 0 || o.ConnectTimeout < 0 || !validAllowedUpdates(o.AllowedUpdates) ||
		(o.Transport != nil && (nilIO(o.Transport) || o.ProxyURL != "" || o.ConnectTimeout != 0)) {
		return ClientOptions{}, nil, invalidDelivery()
	}
	var proxy *url.URL
	if o.ProxyURL != "" {
		proxy, ok = parseClientURL(o.ProxyURL)
		if !ok || (proxy.Path != "" && proxy.Path != "/") || proxy.RawPath != "" {
			return ClientOptions{}, nil, invalidDelivery()
		}
	}
	o.Endpoint = endpoint
	o.FilesEndpoint = filesEndpoint
	if o.PollTimeout == 0 {
		o.PollTimeout = DefaultPollTimeout
	}
	if o.PollTimeout < 2*time.Second || o.PollTimeout > time.Duration(1<<63-1)-time.Second {
		return ClientOptions{}, nil, invalidDelivery()
	}
	if o.Timeout == 0 {
		o.Timeout = DefaultTimeout
	}
	o.AllowedUpdates = slices.Clone(o.AllowedUpdates)
	return o, proxy, nil
}
