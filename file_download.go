package telegraph

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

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
