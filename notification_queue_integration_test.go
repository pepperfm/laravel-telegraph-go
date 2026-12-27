//go:build integration

package telegraph

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/laraveltest"
	"go.laravel.com/notification"
	"go.laravel.com/queue"
	"go.laravel.com/storage"
)

type integrationRecipient struct{ Route NotificationRoute }

func (r integrationRecipient) TelegramRoute() NotificationRoute { return r.Route }

type integrationNotice struct{ Message NotificationMessage }

func (n integrationNotice) Messages(context.Context, integrationRecipient) (notification.Messages, error) {
	return notification.Messages{Channels: []any{n.Message}}, nil
}

type queueWire struct {
	method   string
	values   map[string][]string
	file     string
	contents string
}

type queueFixtureTransport struct {
	t     *testing.T
	calls atomic.Int32
	fail  atomic.Int32
	wire  chan queueWire
}

func (f *queueFixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.calls.Add(1)
	defer func() {
		if err := r.Body.Close(); err != nil {
			f.t.Error("fixture request close failed")
		}
	}()
	if r.Method != http.MethodPost || r.URL.Scheme != "https" || r.URL.Host != "api.telegram.org" {
		f.t.Error("unexpected request destination")
		return nil, errors.New("fixture destination")
	}
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		return nil, errors.New("invalid fixture form")
	}
	defer func() {
		if err := r.MultipartForm.RemoveAll(); err != nil {
			f.t.Error("fixture cleanup")
		}
	}()
	w := queueWire{method: filepath.Base(r.URL.Path), values: r.MultipartForm.Value}
	if w.method == "sendDocument" {
		file, header, err := r.FormFile("document")
		if err != nil {
			return nil, errors.New("missing upload")
		}
		data, readErr := io.ReadAll(io.LimitReader(file, 1024))
		closeErr := file.Close()
		if readErr != nil || closeErr != nil {
			return nil, errors.New("fixture upload read")
		}
		w.file, w.contents = header.Filename, string(data)
	}
	f.wire <- w
	if f.fail.Load() == 3 {
		cancel, ok := r.Context().Value(queueCancellationKey{}).(context.CancelFunc)
		if !ok {
			f.t.Error("missing fixture cancellation hook")
			return nil, errors.New("fixture cancellation hook missing")
		}
		cancel()
		return nil, r.Context().Err()
	}
	if f.fail.Load() == 1 {
		return nil, errors.New("fixture private diagnostic")
	}
	status := 200
	var body string
	if f.fail.Load() == 2 {
		status = 403
		body = `{"ok":false,"error_code":403,"description":"fixture private diagnostic"}`
	} else {
		result := fmt.Sprintf(`{"message_id":42,"chat":{"id":%s,"type":"private"},"date":1`, r.FormValue("chat_id"))
		switch w.method {
		case "sendMessage":
		case "sendPhoto":
			result += `,"photo":[{"file_id":"fixture_photo","file_unique_id":"unique","width":1,"height":1}]`
		case "sendDocument":
			result += `,"document":{"file_id":"fixture_doc","file_unique_id":"unique"}`
		default:
			f.t.Error("unexpected send method")
		}
		body = `{"ok":true,"result":` + result + `}}`
	}
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

type queueFixture struct {
	ctx              context.Context
	q                *queue.Queue
	worker           *queue.Worker
	transport        *queueFixtureTransport
	disk             *storage.Disk
	route, alternate NotificationRoute
}

func newQueueFixture(t *testing.T) queueFixture {
	t.Helper()
	ctx, conn := postgresFixture(t)
	runMigrations(t, ctx, conn)
	if err := queue.CreateTables(ctx); err != nil {
		t.Fatal("queue schema", err)
	}
	s := fixtureStore(t, ctx, conn)
	b := fixtureBot(t, ctx, s, "123:fixture-queue-bot")
	b2 := fixtureBot(t, ctx, s, "456:fixture-queue-other")
	for _, target := range []NotificationRoute{{b.ID, "123"}, {b2.ID, "456"}} {
		if _, _, err := s.FirstOrCreateChat(ctx, target.BotID, target.ChatID, nil); err != nil {
			t.Fatal(err)
		}
	}
	transport := &queueFixtureTransport{t: t, wire: make(chan queueWire, 32)}
	disk := newStorageFixture(t).disk
	cfg := laraveltest.Config()
	cfg.App.BasePath = t.TempDir()
	socket := filepath.Join(os.Getenv("TELEGRAPH_TEST_CLUSTER"), "socket")
	u := url.URL{Scheme: "postgres", User: url.User("telegraph_test"), Host: "localhost", Path: "/telegraph_test"}
	u.RawQuery = url.Values{"host": {socket}, "port": {"5432"}, "sslmode": {"disable"}, "connect_timeout": {"3"}}.Encode()
	cfg.Database = config.Database{Connection: config.Connection{URL: u.String(), MaxConnections: 8}}
	cfg.Queue.Default = "database"
	cfg.Queue.Connections = map[string]config.QueueConnection{"database": {Driver: "database", Table: "jobs", Queue: "default"}, "sync": {Driver: "sync", Queue: "default"}}
	cfg.Queue.Failed = config.FailedJobs{Table: "failed_jobs"}
	app, err := laravel.New(laravel.Options{
		Env: config.NewEnv(nil), Config: cfg, Drivers: []db.Driver{postgres.Driver},
		Packages:             []laravel.Package{NewWithQueue(QueueOptions{Transport: transport, Files: disk})},
		NotificationChannels: []notification.Channel{NewNotificationChannel(transport)},
	})
	if err != nil {
		t.Fatal("queue fixture app", err)
	}
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Error("app close")
		}
	})
	ctx = app.Context(ctx)
	q := queue.From(ctx)
	worker, err := q.Worker("database")
	if err != nil {
		t.Fatal(err)
	}
	return queueFixture{ctx: ctx, q: q, worker: worker, transport: transport, disk: disk, route: NotificationRoute{b.ID, "123"}, alternate: NotificationRoute{b2.ID, "456"}}
}

func (f queueFixture) process(t *testing.T, want queue.Outcome) queue.Processed {
	t.Helper()
	reserved, err := f.worker.Reserve(f.ctx, []string{"default"})
	if err != nil || reserved == nil {
		t.Fatal("expected queued job", err)
	}
	if reserved.Attempts() != 1 {
		t.Fatal("unexpected retry")
	}
	if strings.Contains(string(reserved.Payload()), "fixture-queue-bot") || strings.Contains(string(reserved.Payload()), "fixture-queue-other") {
		t.Fatal("credential serialized")
	}
	result, err := f.worker.Process(f.ctx, reserved)
	if err != nil || result.Outcome != want {
		t.Fatalf("worker outcome: %v, %v, %v", result.Outcome, result.Err, err)
	}
	sizes, ok, err := f.q.Sizes(f.ctx, "database", "default")
	if err != nil || !ok || sizes.Total() != 0 {
		t.Fatal("job retried or not settled", err)
	}
	return result
}

func (f queueFixture) wireCheck(t *testing.T, method string, fields map[string]string) queueWire {
	t.Helper()
	select {
	case w := <-f.transport.wire:
		if w.method != method {
			t.Fatal("method", w.method)
		}
		for key, want := range fields {
			got := w.values[key]
			if len(got) != 1 || got[0] != want {
				t.Errorf("wire field %s mismatch", key)
			}
		}
		return w
	default:
		t.Fatal("missing wire request")
		return queueWire{}
	}
}

func TestPostgresNotificationParity(t *testing.T) {
	f := newQueueFixture(t)
	n, err := NewNotificationMessage(MarkdownV2("*Notice*").WithoutPreview().Silent().ProtectContent().ReplyTo(42).InThread(7))
	if err != nil {
		t.Fatal(err)
	}
	n.BotID, n.ChatID = f.alternate.BotID, f.alternate.ChatID
	to := integrationRecipient{f.route}
	if err := notification.Send(f.ctx, integrationNotice{n}, to); err != nil {
		t.Fatal(err)
	}
	fields := map[string]string{"chat_id": "456", "text": "*Notice*", "parse_mode": "MarkdownV2", "disable_notification": "true", "protect_content": "true", "message_thread_id": "7", "link_preview_options": `{"is_disabled":true}`, "reply_parameters": `{"message_id":42}`}
	f.wireCheck(t, "sendMessage", fields)
	if err := notification.Queue(f.ctx, integrationNotice{n}, to); err != nil {
		t.Fatal(err)
	}
	if f.transport.calls.Load() != 1 {
		t.Fatal("queue delivered eagerly")
	}
	f.process(t, queue.Succeeded)
	f.wireCheck(t, "sendMessage", fields)
	// Old queued JSON shape (new fields absent) retains its original semantics.
	var legacy NotificationMessage
	if err := json.Unmarshal([]byte(`{"text":"<b>legacy</b>","html":true,"without_preview":true}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if err := notification.Queue(f.ctx, integrationNotice{legacy}, to); err != nil {
		t.Fatal(err)
	}
	f.process(t, queue.Succeeded)
	f.wireCheck(t, "sendMessage", map[string]string{"chat_id": "123", "text": "<b>legacy</b>", "parse_mode": "HTML", "link_preview_options": `{"is_disabled":true}`})
	if err := notification.Send(f.ctx, integrationNotice{n}, integrationRecipient{}); err != nil || f.transport.calls.Load() != 3 {
		t.Fatal("zero route not skipped", err)
	}
	if err := notification.Send(f.ctx, integrationNotice{legacy}, integrationRecipient{NotificationRoute{f.route.BotID, "456"}}); !errors.Is(err, sql.ErrNoRows) || f.transport.calls.Load() != 3 {
		t.Fatal("foreign chat accepted", err)
	}
	f.transport.fail.Store(1)
	if err := notification.Queue(f.ctx, integrationNotice{n}, to); err != nil {
		t.Fatal(err)
	}
	result := f.process(t, queue.Failed)
	var delivery *DeliveryError
	if !errors.As(result.Err, &delivery) || !delivery.Unknown || strings.Contains(result.Err.Error(), "fixture private diagnostic") {
		t.Fatal("ambiguous failure contract", result.Err)
	}
	f.wireCheck(t, "sendMessage", fields)
	failed, err := f.q.Failed().All(f.ctx)
	if err != nil || len(failed) != 1 || f.transport.calls.Load() != 4 {
		t.Fatal("native notification terminal state", err)
	}
}

func TestPostgresQueueParity(t *testing.T) {
	f := newQueueFixture(t)
	job, err := NewQueuedRequest(f.route, NotificationMessage{Text: "queued"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := job.Dispatch(f.ctx); err != nil {
		t.Fatal(err)
	}
	if f.transport.calls.Load() != 0 {
		t.Fatal("eager delivery")
	}
	f.process(t, queue.Succeeded)
	f.wireCheck(t, "sendMessage", map[string]string{"chat_id": "123", "text": "queued"})
	if err := f.q.DispatchSync(f.ctx, job); err != nil {
		t.Fatal(err)
	}
	f.wireCheck(t, "sendMessage", map[string]string{"chat_id": "123", "text": "queued"})
	photo, err := NewQueuedRequest(f.route, NotificationMessage{Text: "caption"}, &QueuedAttachment{Kind: QueuedPhoto, FileID: "fixture_photo"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := photo.Dispatch(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.process(t, queue.Succeeded)
	f.wireCheck(t, "sendPhoto", map[string]string{"chat_id": "123", "caption": "caption", "photo": "fixture_photo"})
	if err := f.disk.Put(f.ctx, "fixture/report.txt", []byte("fixture contents")); err != nil {
		t.Fatal(err)
	}
	doc, err := NewQueuedRequest(f.route, NotificationMessage{}, &QueuedAttachment{Kind: QueuedDocument, Path: "fixture/report.txt", Filename: "report.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := doc.Dispatch(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.process(t, queue.Succeeded)
	if w := f.wireCheck(t, "sendDocument", map[string]string{"chat_id": "123"}); w.file != "report.txt" || w.contents != "fixture contents" {
		t.Fatal("file reference did not upload")
	}
	// Missing target and malformed queued payload fail at execution without IO.
	invalid := job
	invalid.Version = 2
	if _, err := f.q.Dispatch(f.ctx, invalid); err != nil {
		t.Fatal(err)
	}
	f.process(t, queue.Failed)
	missing := job
	missing.Route.ChatID = "456"
	if _, err := missing.Dispatch(f.ctx); err != nil {
		t.Fatal(err)
	}
	result := f.process(t, queue.Failed)
	if !errors.Is(result.Err, sql.ErrNoRows) || f.transport.calls.Load() != 4 {
		t.Fatal("missing chat delivery", result.Err)
	}
	f.transport.fail.Store(1)
	id, err := job.Dispatch(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	result = f.process(t, queue.Failed)
	var delivery *DeliveryError
	if !errors.As(result.Err, &delivery) || !delivery.Unknown {
		t.Fatal("unknown delivery", result.Err)
	}
	f.wireCheck(t, "sendMessage", map[string]string{"chat_id": "123"})
	failed, found, err := f.q.Failed().Find(f.ctx, id)
	if err != nil || !found || strings.Contains(failed.Error, "fixture private diagnostic") || f.transport.calls.Load() != 5 {
		t.Fatal("terminal failure state", err)
	}
	f.transport.fail.Store(2)
	if _, err := job.Dispatch(f.ctx); err != nil {
		t.Fatal(err)
	}
	result = f.process(t, queue.Failed)
	if !errors.As(result.Err, &delivery) || delivery.Code != 403 {
		t.Fatal("API failure", result.Err)
	}
	f.wireCheck(t, "sendMessage", map[string]string{"chat_id": "123"})
}
func registerNotificationParity(t *testing.T) {
	t.Run("notification-delivery", func(t *testing.T) {
		parityNotificationSnapshot(t)
		t.Run("native channel and worker", TestPostgresNotificationParity)
		t.Run("native worker cancellation", TestPostgresNotificationCancellation)
		t.Run("strict markup", TestNotificationReviewMarkup)
		t.Run("terminal cancellation boundary", TestNotificationReviewTerminalFailure)
	})
	t.Run("queue-dispatch", func(t *testing.T) {
		parityQueuedRequestValidation(t)
		t.Run("media wire", TestQueuedMediaWire)
		t.Run("native worker", TestPostgresQueueParity)
	})
}

// Cancel the worker context after the fake transport has received a request.
// This exercises the native worker's real settlement path, not a mocked job.
type queueCancellationKey struct{}

func TestPostgresNotificationCancellation(t *testing.T) {
	f := newQueueFixture(t)
	n := integrationNotice{NotificationMessage{Text: "fixture"}}
	to := integrationRecipient{f.route}
	f.transport.fail.Store(3)
	// Synchronous delivery still exposes context identity and uncertainty.
	direct, cancelDirect := context.WithCancel(f.ctx)
	defer cancelDirect()
	direct = context.WithValue(direct, queueCancellationKey{}, cancelDirect)
	err := notification.Send(direct, n, to)
	var delivery *DeliveryError
	if !errors.Is(err, context.Canceled) || !errors.As(err, &delivery) || !delivery.Unknown {
		t.Fatal("direct cancellation contract lost", err)
	}
	f.wireCheck(t, "sendMessage", map[string]string{"chat_id": "123"})
	// Native notification jobs have multiple attempts by default. Cancellation
	// after entering transport must settle the first one as a permanent failure.
	if err := notification.Queue(f.ctx, n, to); err != nil {
		t.Fatal(err)
	}
	reserved, err := f.worker.Reserve(f.ctx, []string{"default"})
	if err != nil || reserved == nil {
		t.Fatal("reserve notification", err)
	}
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	ctx = context.WithValue(ctx, queueCancellationKey{}, cancel)
	result, err := f.worker.Process(ctx, reserved)
	if err != nil || result.Outcome != queue.Failed {
		t.Fatalf("cancelled notification not terminal: outcome=%v err=%v", result.Outcome, err)
	}
	if !errors.As(result.Err, &delivery) || delivery.Kind != CanceledError || !delivery.Unknown {
		t.Fatal("worker lost delivery uncertainty", result.Err)
	}
	f.wireCheck(t, "sendMessage", map[string]string{"chat_id": "123"})
	sizes, ok, err := f.q.Sizes(f.ctx, "database", "default")
	if err != nil || !ok || sizes.Total() != 0 {
		t.Fatal("cancelled notification remained queued", err)
	}
	failed, err := f.q.Failed().All(f.ctx)
	if err != nil || len(failed) != 1 || f.transport.calls.Load() != 2 {
		t.Fatal("expected exactly one permanently failed attempt", err)
	}
}
