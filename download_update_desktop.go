//go:build (darwin && !ios) || windows

package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
)

func downloadUpdate(ctx context.Context, url string, asset releaseAsset, dest string, progress func(float64)) error {
	if asset.Size <= 0 || asset.Size > 128<<20 {
		return errors.New("unsupported update size")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := http.Client{CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 || next.URL.Scheme != "https" {
			return errors.New("invalid update download redirect")
		}
		return nil
	}}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || (res.ContentLength >= 0 && res.ContentLength != asset.Size) {
		return fmt.Errorf("unexpected update download response (HTTP %d)", res.StatusCode)
	}

	file, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	digest := sha256.New()
	writer := &updateDownload{Writer: io.MultiWriter(file, digest), total: asset.Size, progress: progress}
	count, err := io.Copy(writer, io.LimitReader(res.Body, asset.Size+1))
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	if count != asset.Size {
		return errors.New("incomplete update download")
	}
	if asset.Digest != "" && !strings.EqualFold(asset.Digest, fmt.Sprintf("sha256:%x", digest.Sum(nil))) {
		return errors.New("update digest mismatch")
	}
	progress(1)
	return nil
}

type updateDownload struct {
	io.Writer
	total, received int64
	lastFrame       time.Time
	progress        func(float64)
}

func (d *updateDownload) Write(data []byte) (int, error) {
	n, err := d.Writer.Write(data)
	d.received += int64(n)
	if d.received < d.total && time.Since(d.lastFrame) >= 80*time.Millisecond {
		d.lastFrame = time.Now()
		d.progress(float64(d.received) / float64(d.total))
	}
	return n, err
}

func requireNewerVersion(tag, installed string) error {
	next, err := releaseVersion(tag)
	if err != nil {
		return err
	}
	current, err := releaseVersion(installed)
	if err != nil {
		return err
	}
	if slices.Compare(next[:], current[:]) <= 0 {
		return errors.New("update release is not newer than the installed version")
	}
	return nil
}
