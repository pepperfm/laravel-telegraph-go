package telegraph

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"io"
	"maps"
	"mime"
	"mime/multipart"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// FakeDownloadMethod identifies binary file requests in the offline recorder.
const FakeDownloadMethod = "downloadFile"

const (
	maxFakeRequests   = 256
	maxFakeFieldBytes = 1 << 20
	maxFakeParts      = 256
)

// ErrFakeTransport is the safe error for unmatched, invalid or failed fake requests.
var ErrFakeTransport = errors.New("telegraph: offline fake request failed")

// FakeFile describes a captured upload without retaining its bytes.
type FakeFile struct {
	Filename string
	Size     int64
	SHA256   [32]byte
}

// Matches compares a fixture's filename and exact bytes with a captured file.
func (f FakeFile) Matches(filename string, contents []byte) bool {
	return f.Filename == filename && f.Size == int64(len(contents)) && f.SHA256 == sha256.Sum256(contents)
}

// FakeRequest is a copy of the captured SDK wire fields. Credentials in known
// credential fields and the bot token are redacted; use synthetic payloads only.
type FakeRequest struct {
	Method   string
	BotID    int64
	FilePath string
	Fields   map[string]string
	Files    map[string]FakeFile
}

// String avoids accidental payload logging.
func (FakeRequest) String() string { return "telegraph.FakeRequest{redacted}" }

// GoString avoids accidental payload logging.
func (r FakeRequest) GoString() string { return r.String() }

// Matches checks a subset of exact wire fields, including JSON strings.
func (r FakeRequest) Matches(fields map[string]string) bool {
	for key, value := range fields {
		if got, ok := r.Fields[key]; !ok || got != value {
			return false
		}
	}
	return true
}

type fakeReply struct {
	status int
	body   []byte
	fail   bool
}

// FakeTransport is an isolated, concurrency-safe, fail-closed SDK transport.
// It never contacts a network, including for unexpected methods. The zero
// value is usable. Configure replies before invoking the client.
type FakeTransport struct {
	mu       sync.Mutex
	requests []FakeRequest
	replies  map[string]fakeReply
}

// NewFakeTransport creates an empty offline transport with no implicit replies.
func NewFakeTransport() *FakeTransport { return &FakeTransport{} }

// String omits captured payloads and configured response bodies.
func (*FakeTransport) String() string { return "telegraph.FakeTransport{redacted}" }

// GoString omits captured payloads and configured response bodies.
func (f *FakeTransport) GoString() string { return f.String() }

var fakeMethodPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,127}$`)

func (f *FakeTransport) setReply(method string, reply fakeReply) error {
	if f == nil || !fakeMethodPattern.MatchString(method) {
		return ErrFakeTransport
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.replies == nil {
		f.replies = make(map[string]fakeReply)
	}
	if _, ok := f.replies[method]; !ok && len(f.replies) >= maxFakeRequests {
		return ErrFakeTransport
	}
	f.replies[method] = reply
	return nil
}

// Reply sets a repeatable HTTP response for an API method or FakeDownloadMethod.
// Raw bodies allow malformed envelopes and binary file fixtures to be tested.
func (f *FakeTransport) Reply(method string, status int, body []byte) error {
	limit := int64(maxResponseBytes)
	if method == FakeDownloadMethod {
		limit = MaxDownloadBytes
	}
	if status < 200 || status > 599 || int64(len(body)) > limit {
		return ErrFakeTransport
	}
	return f.setReply(method, fakeReply{status: status, body: bytes.Clone(body)})
}

// ReplyResult sets a successful API envelope using a native typed result.
func (f *FakeTransport) ReplyResult(method string, result any) error {
	if method == FakeDownloadMethod {
		return ErrFakeTransport
	}
	body, err := json.Marshal(struct {
		OK     bool `json:"ok"`
		Result any  `json:"result"`
	}{true, result})
	if err != nil {
		return ErrFakeTransport
	}
	return f.Reply(method, http.StatusOK, body)
}

// Fail configures a safe transport failure for a method.
func (f *FakeTransport) Fail(method string) error { return f.setReply(method, fakeReply{fail: true}) }

// Reset clears captured requests, retaining configured replies.
func (f *FakeTransport) Reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = nil
}

// Requests returns detached snapshots of the captured request history.
func (f *FakeTransport) Requests() []FakeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]FakeRequest, len(f.requests))
	for i, r := range f.requests {
		r.Fields = maps.Clone(r.Fields)
		r.Files = maps.Clone(r.Files)
		out[i] = r
	}
	return out
}

// Sent reports whether a method was attempted with matching wire fields.
// A nil fields map matches any request to the method, even a failed attempt.
func (f *FakeTransport) Sent(method string, fields map[string]string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.requests {
		if r.Method == method && r.Matches(fields) {
			return true
		}
	}
	return false
}

// RoundTrip records a bounded request and returns its configured fixture.
func (f *FakeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req == nil {
		return nil, ErrFakeTransport
	}
	record, err := captureFakeRequest(req)
	if err != nil {
		return nil, err
	}
	if f == nil {
		return nil, ErrFakeTransport
	}
	f.mu.Lock()
	if len(f.requests) >= maxFakeRequests {
		f.mu.Unlock()
		return nil, ErrFakeTransport
	}
	f.requests = append(f.requests, record)
	reply, ok := f.replies[record.Method]
	f.mu.Unlock()
	if !ok || reply.fail {
		return nil, ErrFakeTransport
	}
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: reply.status, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(reply.body)), ContentLength: int64(len(reply.body)), Request: req}, nil
}

func captureFakeRequest(req *http.Request) (record FakeRequest, err error) {
	if req.Body != nil {
		defer func() {
			if closeErr := req.Body.Close(); err == nil && closeErr != nil {
				err = ErrFakeTransport
			}
		}()
	}
	if err := req.Context().Err(); err != nil {
		return FakeRequest{}, err
	}
	if req.URL == nil || req.URL.User != nil || req.URL.Opaque != "" || req.URL.RawQuery != "" ||
		req.URL.ForceQuery || req.URL.Fragment != "" || req.URL.RawPath != "" {
		return FakeRequest{}, ErrFakeTransport
	}
	// The fake recognizes the SDK's default and configured gateway prefixes.
	// Never retain the origin, headers, raw URL, or credential-bearing segment.
	path := req.URL.Path
	var prefix string
	switch req.Method {
	case http.MethodPost:
		prefix = "/bot"
	case http.MethodGet:
		prefix = "/file/bot"
	default:
		return FakeRequest{}, ErrFakeTransport
	}
	token, tail, botID, ok := splitFakePath(path, prefix)
	if !ok {
		return FakeRequest{}, ErrFakeTransport
	}
	record = FakeRequest{BotID: botID, Fields: make(map[string]string), Files: make(map[string]FakeFile)}
	if req.Method == http.MethodGet {
		if !safeFilePath(tail) || req.Body != nil && req.Body != http.NoBody {
			return FakeRequest{}, ErrFakeTransport
		}
		record.Method = FakeDownloadMethod
		record.FilePath = strings.ReplaceAll(tail, token, "[redacted]")
		return record, nil
	}
	if !fakeMethodPattern.MatchString(tail) || tail == FakeDownloadMethod {
		return FakeRequest{}, ErrFakeTransport
	}
	record.Method = tail
	if req.Body == nil || req.Body == http.NoBody {
		return record, nil
	}
	contentType := req.Header.Get("Content-Type")
	if contentType == "" {
		b, readErr := io.ReadAll(io.LimitReader(req.Body, 1))
		if readErr != nil || len(b) != 0 {
			return FakeRequest{}, ErrFakeTransport
		}
		return record, nil
	}
	kind, params, parseErr := mime.ParseMediaType(contentType)
	if parseErr != nil || kind != "multipart/form-data" || params["boundary"] == "" {
		return FakeRequest{}, ErrFakeTransport
	}
	limited := &io.LimitedReader{R: req.Body, N: MaxUploadBytes + maxFakeFieldBytes + maxFakeFieldBytes + 1}
	if err := captureFakeParts(req.Context(), multipart.NewReader(limited, params["boundary"]), token, &record); err != nil {
		return FakeRequest{}, err
	}
	if _, err := io.Copy(io.Discard, limited); err != nil || limited.N == 0 {
		return FakeRequest{}, ErrFakeTransport
	}
	if err := req.Context().Err(); err != nil {
		return FakeRequest{}, err
	}
	return record, nil
}

// Gateway prefixes may contain the same marker as the SDK route. Only
// a structurally valid token identifies that route; the remaining file path
// is never searched for another marker.
func splitFakePath(path, prefix string) (string, string, int64, bool) {
	for {
		_, suffix, found := strings.Cut(path, prefix)
		if !found {
			return "", "", 0, false
		}
		token, tail, ok := strings.Cut(suffix, "/")
		if ok && len(token) <= 255 && tokenPattern.MatchString(token) {
			id, _, _ := strings.Cut(token, ":")
			botID, err := strconv.ParseInt(id, 10, 64)
			if err == nil && botID > 0 {
				return token, tail, botID, true
			}
		}
		path = suffix
	}
}

func captureFakeParts(ctx context.Context, reader *multipart.Reader, token string, record *FakeRequest) error {
	var fieldBytes, fileBytes int64
	var secret string
	for i := 0; ; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || i >= maxFakeParts {
			return ErrFakeTransport
		}
		name := part.FormName()
		if name == "" || len(name) > 128 || strings.Contains(name, token) {
			return ErrFakeTransport
		}
		if _, ok := record.Fields[name]; ok {
			return ErrFakeTransport
		}
		if _, ok := record.Files[name]; ok {
			return ErrFakeTransport
		}
		if filename := part.FileName(); filename != "" {
			if !safeFilename(filename) {
				return ErrFakeTransport
			}
			hash := sha256.New()
			n, err := io.Copy(hash, io.LimitReader(part, MaxUploadBytes-fileBytes+1))
			if err != nil || n > MaxUploadBytes-fileBytes {
				return ErrFakeTransport
			}
			fileBytes += n
			var digest [32]byte
			copy(digest[:], hash.Sum(nil))
			record.Files[name] = FakeFile{Filename: strings.ReplaceAll(filename, token, "[redacted]"), Size: n, SHA256: digest}
		} else {
			b, err := io.ReadAll(io.LimitReader(part, maxFakeFieldBytes-fieldBytes+1))
			if err != nil || int64(len(b)) > maxFakeFieldBytes-fieldBytes {
				return ErrFakeTransport
			}
			fieldBytes += int64(len(b))
			value := string(b)
			switch strings.ToLower(name) {
			case "secret_token":
				secret = value
				value = "[redacted]"
			case "token", "bot_token", "api_key", "password", "authorization":
				value = "[redacted]"
			default:
				value = strings.ReplaceAll(value, token, "[redacted]")
			}
			record.Fields[name] = value
		}
	}
	if secret != "" {
		for name, value := range record.Fields {
			record.Fields[name] = strings.ReplaceAll(value, secret, "[redacted]")
		}
		for name, file := range record.Files {
			file.Filename = strings.ReplaceAll(file.Filename, secret, "[redacted]")
			record.Files[name] = file
		}
	}
	return nil
}
