// Package remotezip reads individual files out of a zip archive served over
// HTTP without downloading the whole archive. It relies on HTTP range
// requests: the zip central directory sits at the end of the file, so a
// replay of several hundred megabytes costs a few hundred kilobytes to inspect.
package remotezip

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// blockSize is the granularity of range requests outside the tail. It is
// small because the only thing read from there is the start metadata file,
// which sits at the very beginning of the archive and is under 1 KiB.
const blockSize = 64 << 10

// tailSize is how much of the end of the archive is fetched up front. The
// central directory of a long round is about 1 MiB and the final metadata
// file is written just before it, so one request usually covers both.
const tailSize = 3 << 19 // 1.5 MiB

// ErrNoRangeSupport is returned when the server ignores the Range header. The
// caller must not fall back to a full download: replays are ~800 MB each.
var ErrNoRangeSupport = errors.New("remotezip: server does not support range requests")

// ErrNotFound is returned when a requested file is not in the archive.
var ErrNotFound = errors.New("remotezip: file not found in archive")

// Client extracts files from remote zip archives.
type Client struct {
	HTTP      *http.Client
	UserAgent string
}

// Result is what Extract returns for one archive.
type Result struct {
	Files        map[string][]byte // requested name -> contents (missing names are absent)
	ArchiveSize  int64             // total size of the remote zip in bytes
	BytesFetched int64             // bytes actually transferred
}

// Extract fetches the named files from the zip at url.
func (c *Client) Extract(ctx context.Context, url string, names ...string) (*Result, error) {
	ra := &rangeReader{ctx: ctx, c: c, url: url, blocks: map[int64][]byte{}}
	if err := ra.init(); err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(ra, ra.size)
	if err != nil {
		return nil, fmt.Errorf("remotezip: reading directory of %s: %w", url, err)
	}
	want := make(map[string]bool, len(names))
	for _, n := range names {
		want[n] = true
	}
	res := &Result{Files: map[string][]byte{}, ArchiveSize: ra.size}
	for _, f := range zr.File {
		if !want[f.Name] {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("remotezip: opening %s: %w", f.Name, err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, fmt.Errorf("remotezip: reading %s: %w", f.Name, err)
		}
		res.Files[f.Name] = data
	}
	res.BytesFetched = ra.fetched
	return res, nil
}

// rangeReader is an io.ReaderAt backed by HTTP range requests with a simple
// block cache.
type rangeReader struct {
	ctx       context.Context
	c         *Client
	url       string
	size      int64
	tail      []byte // the last len(tail) bytes of the archive
	tailStart int64
	blocks    map[int64][]byte
	fetched   int64
}

// init fetches the tail, which both proves range support and tells us
// the archive size from the Content-Range header.
func (r *rangeReader) init() error {
	req, err := http.NewRequestWithContext(r.ctx, http.MethodGet, r.url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=-%d", tailSize))
	resp, err := r.do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusPartialContent:
	case http.StatusOK:
		return ErrNoRangeSupport
	default:
		return fmt.Errorf("remotezip: GET %s: %s", r.url, resp.Status)
	}
	// Content-Range: bytes 100-199/200
	cr := resp.Header.Get("Content-Range")
	slash := strings.LastIndexByte(cr, '/')
	if slash < 0 {
		return fmt.Errorf("remotezip: bad Content-Range %q", cr)
	}
	size, err := strconv.ParseInt(cr[slash+1:], 10, 64)
	if err != nil {
		return fmt.Errorf("remotezip: bad Content-Range %q", cr)
	}
	r.size = size
	tail, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	r.fetched += int64(len(tail))
	r.tail = tail
	r.tailStart = size - int64(len(tail))
	return nil
}

func (r *rangeReader) do(req *http.Request) (*http.Response, error) {
	if r.c.UserAgent != "" {
		req.Header.Set("User-Agent", r.c.UserAgent)
	}
	hc := r.c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	return hc.Do(req)
}

func (r *rangeReader) block(b int64) ([]byte, error) {
	if data, ok := r.blocks[b]; ok {
		return data, nil
	}
	lo, hi := b*blockSize, min((b+1)*blockSize, r.size)
	req, err := http.NewRequestWithContext(r.ctx, http.MethodGet, r.url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", lo, hi-1))
	resp, err := r.do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		return nil, fmt.Errorf("remotezip: range GET %s: %s", r.url, resp.Status)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != hi-lo {
		return nil, fmt.Errorf("remotezip: short range read: got %d want %d", len(data), hi-lo)
	}
	r.fetched += int64(len(data))
	r.blocks[b] = data
	return data, nil
}

func (r *rangeReader) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("remotezip: negative offset")
	}
	n := 0
	for n < len(p) && off < r.size {
		if off >= r.tailStart {
			c := copy(p[n:], r.tail[off-r.tailStart:])
			n += c
			off += int64(c)
			continue
		}
		b := off / blockSize
		data, err := r.block(b)
		if err != nil {
			return n, err
		}
		c := copy(p[n:], data[off-b*blockSize:])
		n += c
		off += int64(c)
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}
