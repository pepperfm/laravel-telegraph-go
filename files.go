package telegraph

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// MaxUploadBytes bounds the aggregate attachment bytes per media request.
// The SDK buffers multipart data in memory before sending it.
const MaxUploadBytes int64 = 50 << 20

// uploadBudget is local to one synchronous SDK invocation. It does not own
// readers or start goroutines. The caller must unblock a blocked Read on cancel.
type uploadBudget struct {
	ctx       context.Context
	remaining int64
	failure   error
	names     map[string]struct{}
}

type boundedUploadReader struct {
	budget *uploadBudget
	source io.Reader
}

func (r *boundedUploadReader) Read(p []byte) (int, error) {
	b := r.budget
	if b.failure != nil {
		return 0, b.failure
	}
	if err := b.ctx.Err(); err != nil {
		return 0, b.fail(canceledDelivery(err, false))
	}
	if int64(len(p)) > b.remaining+1 {
		p = p[:int(b.remaining+1)]
	}
	n, err := r.source.Read(p)
	if ctxErr := b.ctx.Err(); ctxErr != nil {
		return 0, b.fail(canceledDelivery(ctxErr, false))
	}
	if n < 0 || n > len(p) {
		return 0, b.fail(&DeliveryError{Kind: TransportError})
	}
	if int64(n) > b.remaining {
		return 0, b.fail(invalidDelivery())
	}
	b.remaining -= int64(n)
	if err != nil && !errors.Is(err, io.EOF) {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return 0, b.fail(canceledDelivery(err, false))
		}
		return 0, b.fail(&DeliveryError{Kind: TransportError})
	}
	if err != nil {
		return n, io.EOF
	}
	if n == 0 && len(p) > 0 {
		return 0, b.fail(&DeliveryError{Kind: TransportError})
	}
	return n, nil
}

func (b *uploadBudget) fail(err error) error {
	b.failure = err
	return err
}

func (b *uploadBudget) delivery(err error) error {
	if b.failure != nil {
		return b.failure
	}
	return safeDelivery(err)
}

func newUploadBudget(ctx context.Context) *uploadBudget {
	return &uploadBudget{ctx: ctx, remaining: MaxUploadBytes, names: make(map[string]struct{})}
}

func nilIO(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	kind := rv.Kind()
	if kind == reflect.Pointer || kind == reflect.Interface || kind == reflect.Map ||
		kind == reflect.Slice || kind == reflect.Chan || kind == reflect.Func {
		return rv.IsNil()
	}
	return false
}

// Do not permit a filename to become a path, header injection or attach URL.
func safeFilename(name string) bool {
	if name == "" || len(name) > 255 || name == "." || name == ".." || !utf8.ValidString(name) || strings.ContainsAny(name, "/\\:\"?#%") {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func validFileRef(s string) bool {
	return validMessageText(s) && !strings.HasPrefix(s, "attach://")
}

func (b *uploadBudget) reader(r io.Reader) (io.Reader, error) {
	if nilIO(r) {
		return nil, invalidDelivery()
	}
	return &boundedUploadReader{budget: b, source: r}, nil
}

// inputFile clones the SDK upload descriptor, not the caller's reader.
// For a nested file, its filename is also its multipart attachment name.
func (b *uploadBudget) inputFile(f models.InputFile, required, nested, inline bool) (models.InputFile, error) {
	if f == nil {
		if required {
			return nil, invalidDelivery()
		}
		return nil, nil
	}
	switch v := f.(type) {
	case *models.InputFileString:
		if v == nil || !validFileRef(v.Data) {
			return nil, invalidDelivery()
		}
		return v, nil
	case *models.InputFileUpload:
		if v == nil || inline || !safeFilename(v.Filename) {
			return nil, invalidDelivery()
		}
		var r io.Reader
		var err error
		if nested {
			r, err = b.attachment(v.Filename, v.Data)
		} else {
			r, err = b.reader(v.Data)
		}
		if err != nil {
			return nil, err
		}
		clone := *v
		clone.Data = r
		return &clone, nil
	default:
		return nil, invalidDelivery()
	}
}

// Reserve the native top-level album/edit fields, even when omitted.
func reservedMediaPart(name string) bool {
	switch name {
	case "media", "chat_id", "message_id", "business_connection_id",
		"reply_markup", "message_thread_id", "direct_messages_topic_id",
		"reply_parameters", "disable_notification", "protect_content",
		"allow_paid_broadcast", "message_effect_id", "inline_message_id":
		return true
	default:
		return false
	}
}

func (b *uploadBudget) attachment(name string, r io.Reader) (io.Reader, error) {
	if !safeFilename(name) || reservedMediaPart(name) {
		return nil, invalidDelivery()
	}
	// Unique attachment names avoid conflicting SDK form parts.
	if _, ok := b.names[name]; ok {
		return nil, invalidDelivery()
	}
	bounded, err := b.reader(r)
	if err != nil {
		return nil, err
	}
	b.names[name] = struct{}{}
	return bounded, nil
}

func (b *uploadBudget) mediaReader(ref string, r io.Reader, inline bool) (io.Reader, error) {
	if strings.HasPrefix(ref, "attach://") {
		if inline {
			return nil, invalidDelivery()
		}
		return b.attachment(strings.TrimPrefix(ref, "attach://"), r)
	}
	if !validFileRef(ref) || !nilIO(r) {
		return nil, invalidDelivery()
	}
	return nil, nil
}

// Clone each supported native SDK media type before replacing attachment readers.
// The remaining SDK variants are outside this parity slice.
func (b *uploadBudget) media(m models.InputMedia, inline bool) (models.InputMedia, error) {
	if nilIO(m) {
		return nil, invalidDelivery()
	}
	r, err := b.mediaReader(m.GetMedia(), m.Attachment(), inline)
	if err != nil {
		return nil, err
	}
	switch v := m.(type) {
	case *models.InputMediaPhoto:
		c := *v
		c.MediaAttachment = r
		return &c, nil
	case *models.InputMediaVideo:
		c := *v
		c.MediaAttachment = r
		// Cover has no separate upload reader in this SDK version.
		if strings.HasPrefix(c.Cover, "attach://") {
			return nil, invalidDelivery()
		}
		c.Thumbnail, err = b.inputFile(c.Thumbnail, false, true, inline)
		return &c, err
	case *models.InputMediaAnimation:
		c := *v
		c.MediaAttachment = r
		c.Thumbnail, err = b.inputFile(c.Thumbnail, false, true, inline)
		return &c, err
	case *models.InputMediaAudio:
		c := *v
		c.MediaAttachment = r
		c.Thumbnail, err = b.inputFile(c.Thumbnail, false, true, inline)
		return &c, err
	case *models.InputMediaDocument:
		c := *v
		c.MediaAttachment = r
		c.Thumbnail, err = b.inputFile(c.Thumbnail, false, true, inline)
		return &c, err
	default:
		return nil, invalidDelivery()
	}
}

// MaxDownloadBytes is the public Telegram Bot API download limit.
const MaxDownloadBytes int64 = 20 << 20

func safeFilePath(path string) bool {
	if path == "" || len(path) > 4096 {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if !safeFilename(part) {
			return false
		}
	}
	return true
}

// GetFile retrieves file metadata through the SDK. It does not expose
// the token-bearing download URL. FilePath may be omitted by Telegram.
func (c *Client) GetFile(ctx context.Context, id string) (*models.File, error) {
	if err := c.ready(ctx); err != nil {
		return nil, err
	}
	if !validFileRef(id) {
		return nil, invalidDelivery()
	}
	file, err := c.sdk.GetFile(ctx, &bot.GetFileParams{FileID: id})
	if err != nil {
		return nil, safeDelivery(err)
	}
	if file == nil || !validFileRef(file.FileID) || !validFileRef(file.FileUniqueID) || file.FileSize < 0 ||
		(file.FilePath != "" && !safeFilePath(file.FilePath)) {
		return nil, badResult()
	}
	return file, nil
}

// DownloadFile obtains fresh metadata and streams binary data to dst.
// It never opens a local path, returns a secret URL, or closes dst.
// The byte count includes any partial write on error. Use a temporary
// destination if atomic storage is required. Caller-owned writers must
// unblock their own Write calls when the context is canceled.
func (c *Client) DownloadFile(ctx context.Context, id string, dst io.Writer) (int64, error) {
	if err := c.ready(ctx); err != nil {
		return 0, err
	}
	if nilIO(dst) || !validFileRef(id) || c.fileHTTP == nil {
		return 0, invalidDelivery()
	}
	ctx, cancel := c.mediaContext(ctx)
	defer cancel()
	file, err := c.GetFile(ctx, id)
	if err != nil {
		return 0, err
	}
	if !safeFilePath(file.FilePath) || file.FileSize > MaxDownloadBytes {
		return 0, invalidDelivery()
	}
	return c.downloadBinary(ctx, file, dst)
}

func fileIOError(err error, status int) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return canceledDelivery(err, false)
	}
	return &DeliveryError{Kind: TransportError, HTTPStatus: status}
}

func fileProtocolError(status int) error {
	return &DeliveryError{Kind: ProtocolError, HTTPStatus: status}
}

func (c *Client) downloadBinary(ctx context.Context, file *models.File, dst io.Writer) (written int64, err error) {
	// The SDK composes the URL; verify its origin and path before using it.
	base, baseErr := url.Parse(c.endpoint)
	link, linkErr := url.Parse(c.sdk.FileDownloadLink(file))
	if baseErr != nil || linkErr != nil || link.Scheme != base.Scheme || link.Host != base.Host ||
		link.User != nil || link.Opaque != "" || link.RawPath != "" || link.RawQuery != "" || link.ForceQuery || link.Fragment != "" ||
		link.Path != base.Path+"/file/bot"+c.sdk.Token()+"/"+file.FilePath {
		return 0, fileProtocolError(0)
	}
	if c.filesEndpoint != "" && c.filesEndpoint != c.endpoint {
		files, parseErr := url.Parse(c.filesEndpoint)
		if parseErr != nil {
			return 0, fileProtocolError(0)
		}
		// Rebase only the already verified SDK path onto trusted operator config.
		link.Scheme, link.Host = files.Scheme, files.Host
		link.Path = files.Path + strings.TrimPrefix(link.Path, base.Path)
	}
	req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, link.String(), nil)
	if reqErr != nil {
		return 0, fileProtocolError(0)
	}
	resp, doErr := c.fileHTTP.Do(req)
	if doErr != nil {
		// The shared response guard returns only safe DeliveryError values.
		var delivery *DeliveryError
		if errors.As(doErr, &delivery) {
			return 0, delivery
		}
		return 0, fileIOError(doErr, 0)
	}
	defer func() {
		closeErr := resp.Body.Close()
		if err == nil && closeErr != nil {
			err = fileIOError(closeErr, resp.StatusCode)
		}
	}()
	if resp.StatusCode != http.StatusOK {
		return 0, &DeliveryError{Kind: HTTPError, HTTPStatus: resp.StatusCode}
	}
	limit := MaxDownloadBytes
	if file.FileSize > 0 {
		limit = file.FileSize
	}
	if resp.ContentLength > limit ||
		(file.FileSize > 0 && resp.ContentLength >= 0 && resp.ContentLength != file.FileSize) {
		return 0, fileProtocolError(resp.StatusCode)
	}
	if resp.ContentLength >= 0 {
		limit = resp.ContentLength
	}
	written, err = copyFileBody(ctx, dst, resp.Body, limit)
	if err != nil {
		return written, err
	}
	if (file.FileSize > 0 && written != file.FileSize) || (resp.ContentLength >= 0 && written != resp.ContentLength) {
		return written, fileProtocolError(resp.StatusCode)
	}
	return written, nil
}

// Read at most one byte beyond the limit; never write that byte to dst.
func copyFileBody(ctx context.Context, dst io.Writer, src io.Reader, limit int64) (int64, error) {
	buf := make([]byte, 32<<10)
	var written int64
	for {
		if err := ctx.Err(); err != nil {
			return written, canceledDelivery(err, false)
		}
		available := min(int64(len(buf)), limit-written+1)
		n, readErr := src.Read(buf[:int(available)])
		if n < 0 || int64(n) > available {
			return written, fileIOError(nil, http.StatusOK)
		}
		if int64(n) > limit-written {
			return written, fileProtocolError(http.StatusOK)
		}
		if err := ctx.Err(); err != nil {
			return written, canceledDelivery(err, false)
		}
		if n > 0 {
			count, writeErr := dst.Write(buf[:n])
			if count < 0 || count > n {
				return written, fileIOError(nil, http.StatusOK)
			}
			written += int64(count)
			if writeErr != nil {
				return written, fileIOError(writeErr, http.StatusOK)
			}
			if count != n {
				return written, fileIOError(io.ErrShortWrite, http.StatusOK)
			}
		}
		if err := ctx.Err(); err != nil {
			return written, canceledDelivery(err, false)
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return written, nil
			}
			return written, fileIOError(readErr, http.StatusOK)
		}
		if n == 0 {
			return written, fileIOError(io.ErrNoProgress, http.StatusOK)
		}
	}
}
