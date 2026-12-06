package telegraph

import (
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/go-telegram/bot"
)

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
