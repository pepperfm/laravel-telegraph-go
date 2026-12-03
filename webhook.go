package telegraph

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/routing"
)

// WebhookAuthHeader is Telegram's webhook authentication header.
const WebhookAuthHeader = "X-Telegram-Bot-Api-Secret-Token"

// MaxWebhookBodyBytes is the ingress limit, including chunked requests.
const MaxWebhookBodyBytes = 1 << 20

// DefaultWebhookTimeout is the cooperative request deadline.
const DefaultWebhookTimeout = 10 * time.Second

// WebhookConfig binds a webhook to a persisted bot ID and a distinct secret.
// Username is an optional operator-confirmed bot username, without @.
// Policy may reject an event using ErrWebhookRejected before its handler runs.
type WebhookConfig struct {
	BotID     int64
	Secret    string `json:"-"`
	Username  string
	Timeout   time.Duration
	Transport http.RoundTripper `json:"-"`
	Policy    UpdateHandler     `json:"-"`
}

func (WebhookConfig) String() string     { return "telegraph.WebhookConfig{redacted}" }
func (c WebhookConfig) GoString() string { return c.String() }

type webhookStore interface {
	FindBot(context.Context, int64) (Bot, error)
	FindChat(context.Context, int64, string) (Chat, error)
	FirstOrCreateChat(context.Context, int64, string, *string) (Chat, bool, error)
}

// Webhook is an immutable bot-bound synchronous HTTP handler. Register its
// Routes in Laravel's Bare routes.
type Webhook struct {
	botID             int64
	secret            [sha256.Size]byte
	username          string
	timeout           time.Duration
	policy            UpdateHandler
	commands, actions map[string]UpdateHandler
	openStore         func(context.Context) (webhookStore, error)
	newClient         func(Bot, time.Duration) (*Client, error)
}

var _ http.Handler = (*Webhook)(nil)

// NewWebhook validates configuration and builds the explicit handler registry.
// It does not open a database or call Telegram at construction time.
func NewWebhook(cfg WebhookConfig, handlers ...Registration) (*Webhook, error) {
	if cfg.BotID <= 0 || !validWebhookSecret(cfg.Secret) || cfg.Timeout < 0 || (cfg.Username != "" && !usernamePattern.MatchString(cfg.Username)) {
		return nil, ErrInvalidInput
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = DefaultWebhookTimeout
	}
	transport := cfg.Transport
	w := &Webhook{botID: cfg.BotID, secret: sha256.Sum256([]byte(cfg.Secret)), username: cfg.Username, timeout: cfg.Timeout, policy: cfg.Policy,
		commands: make(map[string]UpdateHandler), actions: make(map[string]UpdateHandler),
		openStore: func(ctx context.Context) (webhookStore, error) { return NewStore(ctx, db.From(ctx)) }, newClient: func(b Bot, timeout time.Duration) (*Client, error) { return clientWithTransport(b, timeout, transport) }}
	for _, r := range handlers {
		if !validRegistration(r) {
			return nil, ErrInvalidInput
		}
		registry := w.commands
		if r.kind == "action" {
			registry = w.actions
		}
		if _, ok := registry[r.name]; ok {
			return nil, ErrInvalidInput
		}
		registry[r.name] = r.handle
	}
	return w, nil
}

// String redacts authentication material.
func (Webhook) String() string     { return "telegraph.Webhook{redacted}" }
func (w Webhook) GoString() string { return w.String() }

func webhookPath(botID int64) string {
	return "/telegraph/bots/" + strconv.FormatInt(botID, 10) + "/webhook"
}

// Path returns the credential-free URL path for this bot.
func (w *Webhook) Path() string {
	if w == nil {
		return ""
	}
	return webhookPath(w.botID)
}

// Routes mounts a raw POST handler suitable for laravel.Routes.Bare or
// Registrar.Bare, leaving the request body unread until authentication.
func (w *Webhook) Routes(route *routing.Router, _ *config.Config) {
	route.Handle("POST "+w.Path(), w)
}

func (w *Webhook) authenticated(r *http.Request) bool {
	values := r.Header.Values(WebhookAuthHeader)
	if len(values) != 1 || !validWebhookSecret(values[0]) {
		return false
	}
	sum := sha256.Sum256([]byte(values[0]))
	return subtle.ConstantTimeCompare(w.secret[:], sum[:]) == 1
}

func (w *Webhook) ready() bool {
	return w != nil && w.botID > 0 && w.openStore != nil && w.newClient != nil && w.timeout > 0
}

// ServeHTTP handles a single update without background dispatch. It never
// writes upstream or consumer error text to the HTTP response.
func (w *Webhook) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Cache-Control", "no-store")
	status := http.StatusInternalServerError
	// Keep raw handler panics (including their messages) outside HTTP/kernel logs.
	defer func() {
		if recover() != nil {
			status = http.StatusInternalServerError
		}
		rw.WriteHeader(status)
	}()
	status = w.serve(r)
	if status == http.StatusMethodNotAllowed {
		rw.Header().Set("Allow", "POST")
	}
}

func (w *Webhook) serve(r *http.Request) int {
	if !w.ready() {
		return http.StatusInternalServerError
	}
	if r.Method != http.MethodPost {
		return http.StatusMethodNotAllowed
	}
	if r.URL.EscapedPath() != w.Path() || r.URL.RawQuery != "" || r.URL.ForceQuery {
		return http.StatusNotFound
	}
	if !w.authenticated(r) {
		return http.StatusForbidden
	}
	ctx, cancel := context.WithTimeout(r.Context(), w.timeout)
	defer cancel()
	if ctx.Err() != nil {
		return http.StatusServiceUnavailable
	}
	types := r.Header.Values("Content-Type")
	if len(types) != 1 {
		return http.StatusUnsupportedMediaType
	}
	media, _, err := mime.ParseMediaType(types[0])
	if err != nil || media != "application/json" || len(r.Header.Values("Content-Encoding")) != 0 {
		return http.StatusUnsupportedMediaType
	}
	if r.ContentLength > MaxWebhookBodyBytes {
		return http.StatusRequestEntityTooLarge
	}
	if r.Body == nil {
		return http.StatusBadRequest
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, MaxWebhookBodyBytes+1))
	if ctx.Err() != nil {
		return http.StatusServiceUnavailable
	}
	if err != nil {
		return http.StatusBadRequest
	}
	if len(body) > MaxWebhookBodyBytes {
		return http.StatusRequestEntityTooLarge
	}
	u, err := decodeWebhookUpdate(body)
	if err != nil {
		return http.StatusBadRequest
	}
	// Resolve the configured bot, not an ID supplied by the update or token prefix.
	store, err := w.openStore(ctx)
	if err != nil {
		return webhookFailure(ctx, err)
	}
	if store == nil {
		return http.StatusInternalServerError
	}
	b, err := store.FindBot(ctx, w.botID)
	if errors.Is(err, sql.ErrNoRows) {
		return http.StatusForbidden
	}
	if err != nil {
		return webhookFailure(ctx, err)
	}
	if b.ID != w.botID || !tokenPattern.MatchString(b.Token) {
		return http.StatusForbidden
	}
	event, handler, err := w.selectHandler(u)
	if err != nil {
		return http.StatusBadRequest
	}
	if handler == nil {
		return http.StatusOK
	}
	event.Bot, event.store = b, store
	if event.Chat != nil {
		chat, err := store.FindChat(ctx, b.ID, strconv.FormatInt(event.Chat.ID, 10))
		if err == nil {
			event.StoredChat = &chat
		} else if !errors.Is(err, sql.ErrNoRows) {
			return webhookFailure(ctx, err)
		}
	}
	client, err := w.newClient(b, w.timeout)
	if err != nil || client == nil {
		return http.StatusInternalServerError
	}
	defer client.CloseIdleConnections()
	event.Client = client
	if ctx.Err() != nil {
		return http.StatusServiceUnavailable
	}
	if w.policy != nil {
		if err := w.policy(ctx, event); err != nil {
			return webhookFailure(ctx, err)
		}
	}
	if ctx.Err() != nil {
		return http.StatusServiceUnavailable
	}
	if err := handler(ctx, event); err != nil {
		return webhookFailure(ctx, err)
	}
	if ctx.Err() != nil {
		return http.StatusServiceUnavailable
	}
	return http.StatusOK
}

func webhookFailure(ctx context.Context, err error) int {
	if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return http.StatusServiceUnavailable
	}
	if errors.Is(err, ErrWebhookRejected) {
		return http.StatusForbidden
	}
	return http.StatusInternalServerError
}
