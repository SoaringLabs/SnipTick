package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	xdraw "golang.org/x/image/draw"
)

const (
	recentCaptureFormatVersion = 1
	recentCaptureDayDirPrefix  = "day-"
	recentCaptureTempPrefix    = ".tmp-recent-"
	recentCaptureIDPrefix      = "cap-"

	recentCaptureThumbMaxW = 320
	recentCaptureThumbMaxH = 200

	// Guard against decoding an unexpectedly huge PNG on disk just to regenerate a missing thumbnail.
	recentCaptureMaxFallbackDecodeBytes = 64 * 1024 * 1024
)

var errRecentCaptureExpired = errors.New("recent capture date is no longer current")

type recentCaptureMetadata struct {
	Version     int       `json:"version"`
	ID          string    `json:"id"`
	CapturedAt  time.Time `json:"captured_at"`
	LocalDate   string    `json:"local_date"`
	Width       int       `json:"width"`
	Height      int       `json:"height"`
	PNGSize     int       `json:"png_size"`
	PNGFile     string    `json:"png_file"`
	ThumbFile   string    `json:"thumb_file,omitempty"`
	ThumbWidth  int       `json:"thumb_width,omitempty"`
	ThumbHeight int       `json:"thumb_height,omitempty"`
	// Missing means pending. An empty string means recognition found no text.
	OCRText *string `json:"ocr_text,omitempty"`
}

type recentCaptureRecord struct {
	ID          string
	CapturedAt  time.Time
	LocalDate   string
	Width       int
	Height      int
	PNGSize     int
	PNGPath     string
	ThumbPath   string
	ThumbWidth  int
	ThumbHeight int
	OCRText     *string
}

type recentCaptureStore struct {
	root string
	now  func() time.Time
	mu   sync.Mutex
	seq  atomic.Uint64
}

func newRecentCaptureStore(root string) *recentCaptureStore {
	return &recentCaptureStore{root: root}
}

func localDateKey(t time.Time) string {
	return t.Format("2006-01-02")
}

func nextLocalMidnight(now time.Time) time.Time {
	loc := now.Location()
	y, m, d := now.Date()
	return time.Date(y, m, d+1, 0, 0, 0, 0, loc)
}

func isManagedDayDir(name string) (string, bool) {
	if !strings.HasPrefix(name, recentCaptureDayDirPrefix) {
		return "", false
	}
	dateStr := strings.TrimPrefix(name, recentCaptureDayDirPrefix)
	if len(dateStr) != len("2006-01-02") {
		return "", false
	}
	parsed, err := time.Parse("2006-01-02", dateStr)
	if err != nil || parsed.Format("2006-01-02") != dateStr {
		return "", false
	}
	return dateStr, true
}

func isManagedCaptureFilename(name string) bool {
	if !strings.HasPrefix(name, recentCaptureIDPrefix) {
		return false
	}
	return strings.HasSuffix(name, ".png") || strings.HasSuffix(name, ".json")
}

func isSafeCaptureBasename(name, suffix string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if filepath.Base(name) != name || strings.ContainsAny(name, `/\`) {
		return false
	}
	return strings.HasPrefix(name, recentCaptureIDPrefix) && strings.HasSuffix(name, suffix)
}

func (s *recentCaptureStore) nextID(capturedAt time.Time) string {
	seq := s.seq.Add(1)
	return fmt.Sprintf("%s%s-%04d", recentCaptureIDPrefix, capturedAt.UTC().Format("20060102T150405.000000000"), seq)
}

func (s *recentCaptureStore) Save(id string, capturedAt time.Time, pngData, thumbPixels []byte, thumbW, thumbH, width, height int, now time.Time) (recentCaptureRecord, error) {
	if s.root == "" {
		return recentCaptureRecord{}, errors.New("missing recent captures directory")
	}
	if len(pngData) == 0 || width <= 0 || height <= 0 {
		return recentCaptureRecord{}, errors.New("invalid screenshot capture payload")
	}
	if !isSafeCaptureBasename(id, "") {
		id = s.nextID(capturedAt)
	}

	// Build the compact thumbnail outside the filesystem lock.
	thumbPNG, outThumbW, outThumbH := buildRecentThumbnailPNG(pngData, thumbPixels, thumbW, thumbH)

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.now != nil {
		now = s.now()
	}
	capturedLocal := capturedAt.In(now.Location())
	todayKey := localDateKey(now)
	if localDateKey(capturedLocal) != todayKey {
		return recentCaptureRecord{}, errRecentCaptureExpired
	}

	dayDir := filepath.Join(s.root, recentCaptureDayDirPrefix+todayKey)
	if err := os.MkdirAll(dayDir, 0o700); err != nil {
		return recentCaptureRecord{}, err
	}

	pngFile := id + ".png"
	pngPath := filepath.Join(dayDir, pngFile)
	if err := writeAtomicPrivateFile(dayDir, pngFile, pngData); err != nil {
		return recentCaptureRecord{}, err
	}

	var thumbFile, thumbPath string
	if len(thumbPNG) > 0 && outThumbW > 0 && outThumbH > 0 {
		candidate := id + ".thumb.png"
		if err := writeAtomicPrivateFile(dayDir, candidate, thumbPNG); err == nil {
			thumbFile = candidate
			thumbPath = filepath.Join(dayDir, candidate)
		} else {
			log.Printf("recent captures: write thumbnail %s: %v", candidate, err)
			outThumbW, outThumbH = 0, 0
		}
	}

	meta := recentCaptureMetadata{
		Version:     recentCaptureFormatVersion,
		ID:          id,
		CapturedAt:  capturedLocal,
		LocalDate:   todayKey,
		Width:       width,
		Height:      height,
		PNGSize:     len(pngData),
		PNGFile:     pngFile,
		ThumbFile:   thumbFile,
		ThumbWidth:  outThumbW,
		ThumbHeight: outThumbH,
	}
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		_ = os.Remove(pngPath)
		if thumbPath != "" {
			_ = os.Remove(thumbPath)
		}
		return recentCaptureRecord{}, err
	}

	metaFile := id + ".json"
	if err := writeAtomicPrivateFile(dayDir, metaFile, metaBytes); err != nil {
		_ = os.Remove(pngPath)
		if thumbPath != "" {
			_ = os.Remove(thumbPath)
		}
		return recentCaptureRecord{}, err
	}

	return recentCaptureRecord{
		ID:          id,
		CapturedAt:  capturedLocal,
		LocalDate:   todayKey,
		Width:       width,
		Height:      height,
		PNGSize:     len(pngData),
		PNGPath:     pngPath,
		ThumbPath:   thumbPath,
		ThumbWidth:  outThumbW,
		ThumbHeight: outThumbH,
	}, nil
}

func (s *recentCaptureStore) ReconcileAndLoad(now time.Time, cleanOrphans bool) ([]recentCaptureRecord, error) {
	if s.root == "" {
		return nil, errors.New("missing recent captures directory")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.now != nil {
		now = s.now()
	}
	todayKey := localDateKey(now)
	loc := now.Location()

	rootEntries, err := os.ReadDir(s.root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	for _, entry := range rootEntries {
		name := entry.Name()
		fullPath := filepath.Join(s.root, name)
		if !entry.IsDir() && strings.HasPrefix(name, recentCaptureTempPrefix) {
			if rmErr := os.Remove(fullPath); rmErr != nil {
				log.Printf("recent captures: remove temp %s: %v", name, rmErr)
			}
			continue
		}
		if dayDate, ok := isManagedDayDir(name); ok && entry.IsDir() && dayDate != todayKey {
			if rmErr := purgeRecentCaptureDay(fullPath); rmErr != nil {
				log.Printf("recent captures: purge day dir %s: %v", name, rmErr)
			}
		}
	}

	dayDir := filepath.Join(s.root, recentCaptureDayDirPrefix+todayKey)
	dayEntries, err := os.ReadDir(dayDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	referenced := make(map[string]struct{}, len(dayEntries))
	var records []recentCaptureRecord

	for _, entry := range dayEntries {
		name := entry.Name()
		fullPath := filepath.Join(dayDir, name)
		if !entry.IsDir() && strings.HasPrefix(name, recentCaptureTempPrefix) {
			if rmErr := os.Remove(fullPath); rmErr != nil {
				log.Printf("recent captures: remove day temp %s: %v", name, rmErr)
			}
			continue
		}
		if !entry.Type().IsRegular() || !isSafeCaptureBasename(name, ".json") {
			continue
		}

		raw, readErr := os.ReadFile(fullPath)
		if readErr != nil {
			log.Printf("recent captures: read metadata %s: %v", name, readErr)
			continue
		}
		var meta recentCaptureMetadata
		if unmarshalErr := json.Unmarshal(raw, &meta); unmarshalErr != nil {
			log.Printf("recent captures: decode metadata %s: %v", name, unmarshalErr)
			continue
		}
		if !validRecentCaptureMetadata(meta) || name != meta.ID+".json" {
			log.Printf("recent captures: ignore invalid metadata %s", name)
			continue
		}

		capturedLocal := meta.CapturedAt.In(loc)
		if localDateKey(capturedLocal) != todayKey {
			// A timezone or clock jump moved this capture outside today's local date.
			_ = os.Remove(fullPath)
			_ = os.Remove(filepath.Join(dayDir, meta.PNGFile))
			if meta.ThumbFile != "" && isSafeCaptureBasename(meta.ThumbFile, ".png") {
				_ = os.Remove(filepath.Join(dayDir, meta.ThumbFile))
			}
			continue
		}

		pngPath := filepath.Join(dayDir, meta.PNGFile)
		pngInfo, statErr := os.Lstat(pngPath)
		if statErr != nil || !pngInfo.Mode().IsRegular() || pngInfo.Size() <= 0 {
			log.Printf("recent captures: missing png for %s", meta.ID)
			continue
		}

		var thumbPath string
		thumbW, thumbH := meta.ThumbWidth, meta.ThumbHeight
		if meta.ThumbFile != "" && isSafeCaptureBasename(meta.ThumbFile, ".png") {
			candidate := filepath.Join(dayDir, meta.ThumbFile)
			if thumbInfo, err := os.Lstat(candidate); err == nil && thumbInfo.Mode().IsRegular() && thumbInfo.Size() > 0 {
				thumbPath = candidate
				referenced[meta.ThumbFile] = struct{}{}
			} else {
				thumbW, thumbH = 0, 0
			}
		}

		referenced[name] = struct{}{}
		referenced[meta.PNGFile] = struct{}{}
		pngSize := int(pngInfo.Size())
		if pngSize <= 0 {
			pngSize = meta.PNGSize
		}
		records = append(records, recentCaptureRecord{
			ID:          meta.ID,
			CapturedAt:  capturedLocal,
			LocalDate:   todayKey,
			Width:       meta.Width,
			Height:      meta.Height,
			PNGSize:     pngSize,
			PNGPath:     pngPath,
			ThumbPath:   thumbPath,
			ThumbWidth:  thumbW,
			ThumbHeight: thumbH,
			OCRText:     meta.OCRText,
		})
	}

	if cleanOrphans {
		for _, entry := range dayEntries {
			name := entry.Name()
			if entry.IsDir() || strings.HasPrefix(name, recentCaptureTempPrefix) {
				continue
			}
			if !isManagedCaptureFilename(name) {
				continue
			}
			if _, ok := referenced[name]; ok {
				continue
			}
			_ = os.Remove(filepath.Join(dayDir, name))
		}
	}

	sortRecentCaptureRecords(records)
	return records, nil
}

func purgeRecentCaptureDay(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var kept bool
	var cleanupErr error
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || (!isManagedCaptureFilename(name) && !strings.HasPrefix(name, recentCaptureTempPrefix)) {
			kept = true
			continue
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			cleanupErr = errors.Join(cleanupErr, err)
		}
	}
	if !kept && cleanupErr == nil {
		return os.Remove(dir)
	}
	return cleanupErr
}

func (s *recentCaptureStore) ReadPNG(record recentCaptureRecord) ([]byte, error) {
	if record.PNGPath == "" {
		return nil, errors.New("missing screenshot path")
	}
	data, err := os.ReadFile(record.PNGPath)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("empty screenshot file")
	}
	return data, nil
}

func (s *recentCaptureStore) WriteOCRText(record recentCaptureRecord, text string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.now != nil {
		now = s.now()
	}
	day := localDateKey(now)
	if record.LocalDate != day || localDateKey(record.CapturedAt.In(now.Location())) != day {
		return errRecentCaptureExpired
	}
	dir := filepath.Join(s.root, recentCaptureDayDirPrefix+day)
	if s.root == "" || !isSafeCaptureBasename(record.ID, "") || record.PNGPath != filepath.Join(dir, record.ID+".png") {
		return errors.New("invalid recent capture path")
	}
	if info, err := os.Lstat(record.PNGPath); err != nil {
		return err
	} else if !info.Mode().IsRegular() {
		return errors.New("invalid recent capture image")
	}

	name := record.ID + ".json"
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	var meta recentCaptureMetadata
	if err := json.Unmarshal(raw, &meta); err != nil {
		return err
	}
	if !validRecentCaptureMetadata(meta) || meta.ID != record.ID || !meta.CapturedAt.Equal(record.CapturedAt) {
		return errors.New("invalid recent capture metadata")
	}
	meta.OCRText = &text
	raw, err = json.Marshal(meta)
	if err != nil {
		return err
	}
	return writeAtomicPrivateFile(dir, name, raw)
}

// Delete reports whether the image is gone, even if removing its metadata failed.
func (s *recentCaptureStore) Delete(record recentCaptureRecord) (bool, error) {
	dayDir := filepath.Dir(record.PNGPath)
	day := filepath.Base(dayDir)
	_, managedDay := isManagedDayDir(day)
	if s.root == "" || !managedDay || dayDir != filepath.Join(s.root, day) ||
		!isSafeCaptureBasename(record.ID, "") || record.PNGPath != filepath.Join(dayDir, record.ID+".png") {
		return false, errors.New("invalid recent capture path")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := os.OpenRoot(s.root)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	defer root.Close()

	// Leave the original and its metadata usable if the thumbnail cannot be removed.
	for _, suffix := range []string{".thumb.png", ".png", ".json"} {
		path := filepath.Join(day, record.ID+suffix)
		info, err := root.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil && !info.Mode().IsRegular() {
			err = fmt.Errorf("unexpected file type for %s", path)
		}
		if err == nil {
			err = root.Remove(path)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return suffix == ".json", err
		}
	}
	return true, nil
}

func (s *recentCaptureStore) LoadThumbnailRGBA(record recentCaptureRecord) (*image.RGBA, error) {
	if record.ThumbPath != "" {
		if rgba, err := decodePNGFileToRGBA(record.ThumbPath, 0); err == nil {
			return rgba, nil
		}
	}
	if record.PNGPath == "" {
		return nil, errors.New("missing screenshot path")
	}
	info, err := os.Stat(record.PNGPath)
	if err != nil {
		return nil, err
	}
	if info.Size() > recentCaptureMaxFallbackDecodeBytes {
		return nil, fmt.Errorf("screenshot too large for fallback thumbnail decode (%d bytes)", info.Size())
	}
	rgba, err := decodePNGFileToRGBA(record.PNGPath, recentCaptureMaxFallbackDecodeBytes)
	if err != nil {
		return nil, err
	}
	return scaleRGBAFit(rgba, recentCaptureThumbMaxW, recentCaptureThumbMaxH), nil
}

func validRecentCaptureMetadata(meta recentCaptureMetadata) bool {
	if meta.Version != recentCaptureFormatVersion {
		return false
	}
	if !isSafeCaptureBasename(meta.ID, "") {
		return false
	}
	if meta.CapturedAt.IsZero() || meta.Width <= 0 || meta.Height <= 0 || meta.PNGSize <= 0 {
		return false
	}
	if meta.PNGFile != meta.ID+".png" {
		return false
	}
	if meta.ThumbFile != "" && meta.ThumbFile != meta.ID+".thumb.png" {
		return false
	}
	return true
}

func sortRecentCaptureRecords(records []recentCaptureRecord) {
	slices.SortFunc(records, func(a, b recentCaptureRecord) int {
		if !a.CapturedAt.Equal(b.CapturedAt) {
			if a.CapturedAt.After(b.CapturedAt) {
				return -1
			}
			return 1
		}
		return strings.Compare(b.ID, a.ID)
	})
}

func writeAtomicPrivateFile(dir, name string, data []byte) error {
	file, err := os.CreateTemp(dir, recentCaptureTempPrefix+"*")
	if err != nil {
		return err
	}
	tmpPath := file.Name()
	defer os.Remove(tmpPath)

	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, filepath.Join(dir, name))
}

func fitThumbnailDimensions(srcW, srcH, maxW, maxH int) (int, int) {
	if srcW <= 0 || srcH <= 0 || maxW <= 0 || maxH <= 0 {
		return 0, 0
	}
	scale := math.Min(1, math.Min(float64(maxW)/float64(srcW), float64(maxH)/float64(srcH)))
	w := max(1, int(math.Round(float64(srcW)*scale)))
	h := max(1, int(math.Round(float64(srcH)*scale)))
	return w, h
}

func scaleRGBAFit(src *image.RGBA, maxW, maxH int) *image.RGBA {
	if src == nil {
		return nil
	}
	b := src.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	dstW, dstH := fitThumbnailDimensions(srcW, srcH, maxW, maxH)
	if dstW <= 0 || dstH <= 0 {
		return nil
	}
	if dstW == srcW && dstH == srcH && b.Min.X == 0 && b.Min.Y == 0 {
		return src
	}
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	xdraw.BiLinear.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	return dst
}

func buildRecentThumbnailPNG(pngData, thumbPixels []byte, thumbW, thumbH int) ([]byte, int, int) {
	var src *image.RGBA
	if thumbW > 0 && thumbH > 0 && len(thumbPixels) == thumbW*thumbH*4 {
		src = &image.RGBA{
			Pix:    thumbPixels,
			Stride: thumbW * 4,
			Rect:   image.Rect(0, 0, thumbW, thumbH),
		}
	} else if len(pngData) > 0 && len(pngData) <= recentCaptureMaxFallbackDecodeBytes {
		img, err := png.Decode(bytes.NewReader(pngData))
		if err == nil {
			src = imageToRGBA(img)
		}
	}
	if src == nil {
		return nil, 0, 0
	}
	scaled := scaleRGBAFit(src, recentCaptureThumbMaxW, recentCaptureThumbMaxH)
	if scaled == nil {
		return nil, 0, 0
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, scaled); err != nil {
		return nil, 0, 0
	}
	return buf.Bytes(), scaled.Bounds().Dx(), scaled.Bounds().Dy()
}

func decodePNGFileToRGBA(path string, maxBytes int64) (*image.RGBA, error) {
	if maxBytes > 0 {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if info.Size() > maxBytes {
			return nil, fmt.Errorf("file exceeds size limit (%d bytes)", info.Size())
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil, err
	}
	return imageToRGBA(img), nil
}

func imageToRGBA(src image.Image) *image.RGBA {
	if rgba, ok := src.(*image.RGBA); ok && rgba.Bounds().Min == (image.Point{}) {
		return rgba
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}
