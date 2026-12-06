package telegraph

import (
	"bytes"
	"errors"
	"flag"
	"strings"
	"testing"

	"go.laravel.com/console"
)

func TestConsoleReviewBotID(t *testing.T) {
	for _, operation := range []string{"new-chat", "set-webhook", "unset-webhook", "debug-webhook"} {
		t.Run(operation, func(t *testing.T) {
			for _, value := range []string{"010", "0x8", "0b1000", "0o10", "1_0", "+10", "-1", "0", "9223372036854775808", " 10", ""} {
				t.Run("flag "+value, func(t *testing.T) {
					cmd := &telegraphCommand{operation: operation}
					flags := flag.NewFlagSet(cmd.Name(), flag.ContinueOnError)
					flags.SetOutput(&bytes.Buffer{})
					if err := func() error { cmd.Flags(flags); return flags.Parse([]string{"--bot=" + value}) }(); err != nil {
						// The parser may reject invalid input before Run.
						return
					}
					out := console.New(strings.NewReader("10\n"), &bytes.Buffer{}, &bytes.Buffer{})
					if id, err := cmd.storedBotID(t.Context(), out); id != 0 || !errors.Is(err, ErrInvalidInput) {
						t.Error("invalid explicit bot ID accepted or replaced by prompt")
					}
				})
			}
			for _, value := range []string{"010", "0x8", "+10", "0", "-1", "9223372036854775808"} {
				t.Run("prompt "+value, func(t *testing.T) {
					cmd := &telegraphCommand{operation: operation}
					out := console.New(strings.NewReader(value+"\n"), &bytes.Buffer{}, &bytes.Buffer{})
					if id, err := cmd.storedBotID(t.Context(), out); id != 0 || !errors.Is(err, ErrInvalidInput) {
						t.Error("invalid prompted bot ID accepted")
					}
				})
			}
			for _, tc := range []struct {
				value string
				want  int64
			}{{"8", 8}, {"10", 10}, {"9223372036854775807", 9223372036854775807}} {
				t.Run("canonical "+tc.value, func(t *testing.T) {
					cmd := &telegraphCommand{operation: operation}
					flags := flag.NewFlagSet(cmd.Name(), flag.ContinueOnError)
					flags.SetOutput(&bytes.Buffer{})
					cmd.Flags(flags)
					if err := flags.Parse([]string{"--bot=" + tc.value}); err != nil {
						t.Fatal(err)
					}
					out := console.New(nil, &bytes.Buffer{}, &bytes.Buffer{})
					if id, err := cmd.storedBotID(t.Context(), out); err != nil || id != tc.want {
						t.Fatal("canonical flag rejected", err)
					}
					prompt := console.New(strings.NewReader(tc.value+"\n"), &bytes.Buffer{}, &bytes.Buffer{})
					if id, err := (&telegraphCommand{operation: operation}).storedBotID(t.Context(), prompt); err != nil || id != tc.want {
						t.Fatal("canonical prompt rejected", err)
					}
				})
			}
		})
	}
}

func TestFakeReviewDownloadPath(t *testing.T) {
	for _, endpoint := range []string{"", "https://example.test/gateway/file/bot-assets"} {
		t.Run(endpoint, func(t *testing.T) {
			for _, path := range []string{"docs/file/bot-assets/report.txt", "file/bot-assets/report.txt", "docs/file/bot/photo.txt", "docs/report.txt"} {
				t.Run(path, func(t *testing.T) {
					f := NewFakeTransport()
					c, err := NewClientWithOptions(Bot{ID: 1, Token: "123:fixture"}, ClientOptions{Endpoint: endpoint, Transport: f})
					if err != nil {
						t.Fatal(err)
					}
					defer c.CloseIdleConnections()
					fakeReplyJSON(t, f, "getFile", `{"ok":true,"result":{"file_id":"fixture_file","file_unique_id":"unique","file_path":"`+path+`","file_size":6}}`)
					if err := f.Reply(FakeDownloadMethod, 200, []byte("binary")); err != nil {
						t.Fatal(err)
					}
					var dst bytes.Buffer
					if n, err := c.DownloadFile(t.Context(), "fixture_file", &dst); err != nil || n != 6 || dst.String() != "binary" {
						t.Fatal("valid download path failed", err)
					}
					records := f.Requests()
					if len(records) != 2 || records[1].Method != FakeDownloadMethod || records[1].BotID != 123 || records[1].FilePath != path {
						t.Fatal("download path capture mismatch")
					}
				})
			}
		})
	}
}
