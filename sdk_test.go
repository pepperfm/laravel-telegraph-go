package telegraph

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot"
)

var errUnexpectedTestDestination = errors.New("unexpected test destination")

// The transport permits connections only to the fixture listener. It never
// uses environment proxies or follows redirects.
func loopbackTransport(address string) *http.Transport {
	dialer := &net.Dialer{Timeout: time.Second}
	return &http.Transport{
		DialContext: func(ctx context.Context, network, requested string) (net.Conn, error) {
			if network != "tcp" || requested != address {
				return nil, errUnexpectedTestDestination
			}
			return dialer.DialContext(ctx, "tcp", address)
		},
	}
}

func newTestBot(t *testing.T, handler http.HandlerFunc) *bot.Bot {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	transport := loopbackTransport(server.Listener.Addr().String())
	t.Cleanup(transport.CloseIdleConnections)
	client := &http.Client{
		Transport: transport,
		Timeout:   2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	b, err := bot.New("123:fixture", bot.WithSkipGetMe(), bot.WithServerURL(server.URL),
		bot.WithHTTPClient(time.Second, client))
	if err != nil {
		t.Fatal("SDK initialization failed")
	}
	return b
}

func TestSDKGetMeContract(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		wantError bool
		wantKind  error
	}{
		{"success", http.StatusOK, `{"ok":true,"result":{"id":123,"is_bot":true,"first_name":"Example","username":"example_bot"}}`, false, nil},
		{"api rejected", http.StatusOK, `{"ok":false,"error_code":400,"description":"bad request"}`, true, bot.ErrorBadRequest},
		{"http rejected", http.StatusForbidden, `{"ok":false,"error_code":403,"description":"forbidden"}`, true, bot.ErrorForbidden},
		{"http gateway error", http.StatusBadGateway, "bad gateway", true, nil},
		{"malformed response", http.StatusOK, "{", true, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newTestBot(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/getMe") {
					t.Error("unexpected SDK request")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				if _, err := io.WriteString(w, tt.body); err != nil {
					t.Error("response write failed")
				}
			})
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			me, err := b.GetMe(ctx)
			if (err != nil) != tt.wantError {
				t.Fatal("unexpected SDK error result")
			}
			if tt.wantKind != nil && !errors.Is(err, tt.wantKind) {
				t.Fatal("unexpected SDK error kind")
			}
			if !tt.wantError && (me == nil || me.ID != 123 || me.Username != "example_bot") {
				t.Fatal("unexpected typed result")
			}
		})
	}
}

func blockingHandler(started chan<- struct{}) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
			w.WriteHeader(http.StatusGatewayTimeout)
		}
	}
}

func TestSDKDeadline(t *testing.T) {
	started := make(chan struct{}, 1)
	b := newTestBot(t, blockingHandler(started))
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	if _, err := b.GetMe(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("SDK did not propagate deadline")
	}
	select {
	case <-started:
	default:
		t.Fatal("deadline expired before the request reached the server")
	}
}

func TestSDKCancellation(t *testing.T) {
	started := make(chan struct{}, 1)
	b := newTestBot(t, blockingHandler(started))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result := make(chan error, 1)
	go func() {
		_, err := b.GetMe(ctx)
		result <- err
	}()

	select {
	case <-started:
		cancel()
	case <-ctx.Done():
		t.Fatal("request did not reach the server")
	}

	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("SDK did not cancel the in-flight request")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("SDK did not return after cancellation")
	}
}

func TestSDKPreCanceledContext(t *testing.T) {
	b := newTestBot(t, func(w http.ResponseWriter, _ *http.Request) {
		t.Error("pre-canceled request reached the server")
		w.WriteHeader(http.StatusBadRequest)
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := b.GetMe(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("SDK did not propagate cancellation")
	}
}

func TestLoopbackTransportRejectsOtherListener(t *testing.T) {
	allowed := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(allowed.Close)
	other := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(other.Close)
	transport := loopbackTransport(allowed.Listener.Addr().String())
	t.Cleanup(transport.CloseIdleConnections)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	conn, err := transport.DialContext(ctx, "tcp", other.Listener.Addr().String())
	if conn != nil {
		if closeErr := conn.Close(); closeErr != nil {
			t.Error("unexpected connection close failed")
		}
		t.Fatal("connection to an unrelated listener established")
	}
	if !errors.Is(err, errUnexpectedTestDestination) {
		t.Fatal("expected explicit test destination rejection")
	}
}
