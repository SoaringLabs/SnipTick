//go:build (darwin && !ios) || windows

package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"image/png"
	"io"

	webp "github.com/mayahiro/go-webp"
)

func encodeScreenshotWebP(w io.Writer, data []byte) error {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("decode screenshot for WebP export: %w", err)
	}
	profile, err := screenshotPNGColorProfile(data)
	if err != nil {
		return err
	}
	return webp.EncodeWithMetadata(w, img, &webp.Options{Mode: webp.ModeFast}, &webp.Metadata{ICCProfile: profile})
}

// The standard PNG decoder does not expose iCCP, which precedes the first IDAT.
// Preserve it verbatim so wide-gamut screenshot pixels retain their meaning.
func screenshotPNGColorProfile(data []byte) ([]byte, error) {
	const signatureSize, chunkOverhead = 8, 12
	const maxProfileBytes = 4 << 20
	for chunks := data[signatureSize:]; len(chunks) >= chunkOverhead; {
		size := int(binary.BigEndian.Uint32(chunks[:4]))
		if size > len(chunks)-chunkOverhead {
			return nil, errors.New("truncated screenshot PNG chunk")
		}
		switch string(chunks[4:8]) {
		case "IDAT", "IEND":
			return nil, nil
		case "iCCP":
			payload := chunks[8 : 8+size]
			separator := bytes.IndexByte(payload, 0)
			if separator <= 0 || separator+2 >= len(payload) || payload[separator+1] != 0 {
				return nil, errors.New("invalid screenshot PNG color profile")
			}
			reader, err := zlib.NewReader(bytes.NewReader(payload[separator+2:]))
			if err != nil {
				return nil, fmt.Errorf("read screenshot PNG color profile: %w", err)
			}
			defer reader.Close()
			profile, err := io.ReadAll(io.LimitReader(reader, maxProfileBytes+1))
			if err != nil {
				return nil, fmt.Errorf("read screenshot PNG color profile: %w", err)
			}
			if len(profile) == 0 || len(profile) > maxProfileBytes {
				return nil, errors.New("unsupported screenshot PNG color profile size")
			}
			return profile, nil
		}
		chunks = chunks[chunkOverhead+size:]
	}
	return nil, nil
}
