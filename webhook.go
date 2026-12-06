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
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/go-telegram/bot/models"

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

// Webhook is a bot-bound synchronous HTTP handler. Register its
// Routes in Laravel's Bare routes.
type Webhook struct {
	botID             int64
	secret            [sha256.Size]byte
	username          string
	timeout           time.Duration
	policy            UpdateHandler
	commands, actions map[string]UpdateHandler
	typed             *updateRoutes
	polling           *atomic.Bool
	middlewares       []UpdateMiddleware
	openStore         func(context.Context) (webhookStore, error)
	newClient         func(Bot, time.Duration) (*Client, error)
}

var _ http.Handler = (*Webhook)(nil)

// NewWebhook validates configuration and builds the explicit handler registry.
// It does not open a database or call Telegram at construction time.
func NewWebhook(cfg WebhookConfig, handlers ...Registration) (*Webhook, error) {
	return NewWebhookWithOptions(cfg, WebhookOptions{}, handlers...)
}

// WebhookOptions configures the event client and middleware. When its timeout
// is zero, Client inherits the webhook timeout. Middlewares run in order.
type WebhookOptions struct {
	Client      ClientOptions
	Middlewares []UpdateMiddleware `json:"-"`
}

// NewWebhookWithOptions constructs a webhook without opening a store or
// contacting Telegram. Supply the transport in only one configuration.
func NewWebhookWithOptions(cfg WebhookConfig, options WebhookOptions, handlers ...Registration) (*Webhook, error) {
	if cfg.BotID <= 0 || !validWebhookSecret(cfg.Secret) || cfg.Timeout < 0 || (cfg.Username != "" && !usernamePattern.MatchString(cfg.Username)) {
		return nil, ErrInvalidInput
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = DefaultWebhookTimeout
	}
	if cfg.Transport != nil {
		if options.Client.Transport != nil {
			return nil, ErrInvalidInput
		}
		options.Client.Transport = cfg.Transport
	}
	if options.Client.Timeout == 0 {
		options.Client.Timeout = cfg.Timeout
	}
	clientOptions, proxy, err := options.Client.normalized()
	if err != nil {
		return nil, err
	}
	for _, middleware := range options.Middlewares {
		if middleware == nil {
			return nil, ErrInvalidInput
		}
	}
	w := &Webhook{botID: cfg.BotID, secret: sha256.Sum256([]byte(cfg.Secret)), username: cfg.Username, timeout: cfg.Timeout, policy: cfg.Policy,
		commands: make(map[string]UpdateHandler), actions: make(map[string]UpdateHandler), typed: &updateRoutes{}, polling: &atomic.Bool{},
		middlewares: slices.Clone(options.Middlewares),
		openStore:   func(ctx context.Context) (webhookStore, error) { return NewStore(ctx, db.From(ctx)) },
		newClient:   func(b Bot, _ time.Duration) (*Client, error) { return newConfiguredClient(b, clientOptions, proxy) },
	}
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
	routes := w.typed.snapshot()
	u, err := decodeWebhookUpdate(body, len(routes) != 0)
	if err != nil {
		return http.StatusBadRequest
	}
	return w.dispatchUpdate(ctx, u, routes, nil)
}

// dispatchUpdate is the common synchronous, bot-bound dispatch path.
// HTTP ingress authenticates and decodes before calling it.
func (w *Webhook) dispatchUpdate(ctx context.Context, u *models.Update, routes []updateRoute, run *pollingRun) int {
	store, b, status := w.resolveBot(ctx)
	if status != http.StatusOK {
		return status
	}
	if run != nil && (run.bot.ID != b.ID || run.bot.Token != b.Token) {
		return http.StatusForbidden
	}
	if u == nil {
		return http.StatusOK
	}
	event, handler, err := w.selectHandler(u)
	if err != nil {
		return http.StatusBadRequest
	}
	if handler == nil {
		handler, err = matchTyped(&event, routes)
		if err != nil {
			return http.StatusBadRequest
		}
		if handler == nil {
			return http.StatusOK
		}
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
	var client *Client
	if run != nil {
		client = run.client
	} else {
		client, err = w.newClient(b, w.timeout)
		if err != nil || client == nil {
			return http.StatusInternalServerError
		}
		defer client.CloseIdleConnections()
	}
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
	if err := w.handle(ctx, event, handler); err != nil {
		return webhookFailure(ctx, err)
	}
	if ctx.Err() != nil {
		return http.StatusServiceUnavailable
	}
	return http.StatusOK
}

// Resolve bot identity from the caller's Laravel application context.
func (w *Webhook) resolveBot(ctx context.Context) (webhookStore, Bot, int) {
	// Resolve the configured bot, not an ID supplied by the update or token prefix.
	store, err := w.openStore(ctx)
	if err != nil {
		return nil, Bot{}, webhookFailure(ctx, err)
	}
	if store == nil {
		return nil, Bot{}, http.StatusInternalServerError
	}
	b, err := store.FindBot(ctx, w.botID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, Bot{}, http.StatusForbidden
	}
	if err != nil {
		return nil, Bot{}, webhookFailure(ctx, err)
	}
	if b.ID != w.botID || !tokenPattern.MatchString(b.Token) {
		return nil, Bot{}, http.StatusForbidden
	}
	return store, b, http.StatusOK
}

func (w *Webhook) handle(ctx context.Context, event UpdateContext, handler UpdateHandler) error {
	for i := len(w.middlewares) - 1; i >= 0; i-- {
		middleware, next := w.middlewares[i], handler
		handler = func(ctx context.Context, event UpdateContext) error {
			var state atomic.Int32
			defer state.CompareAndSwap(0, 2)
			return middleware(ctx, event, func(ctx context.Context, event UpdateContext) error {
				if !state.CompareAndSwap(0, 1) {
					return ErrInvalidInput
				}
				return next(ctx, event)
			})
		}
	}
	return handler(ctx, event)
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
