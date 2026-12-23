//go:build darwin && !ios

package main

/*
#include <stdlib.h>
#include "native.h"
*/
import "C"

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unsafe"
)

const (
	ocrWorkerArg        = "--local-ocr-worker"
	ocrIdleTimeout      = 10 * time.Second
	ocrText        byte = iota
	ocrFile
	ocrRedact
	ocrTranslation
	ocrAutomatic
	ocrLatin
	ocrBilingual
	ocrEnglish
)

type englishSegment struct {
	Offset int
	Text   string
	PNG    []byte
}

type ocrResult struct {
	Segments   []englishSegment `json:",omitempty"`
	OK         bool
	Confidence float32 `json:",omitempty"`
	Text       string
	Regions    []redactionCandidate
}

type ocrJob struct {
	kind  byte
	data  []byte
	ctx   context.Context
	reply chan ocrResult
}

type ocrQueue struct {
	once       sync.Once
	manual     chan ocrJob
	background chan ocrJob
}

var localOCR, multilingualOCR ocrQueue

// warm starts the local OCR worker before the first user capture. The tiny
// transparent PNG is intentionally not a real screenshot and its result is ignored.
func (q *ocrQueue) warm() {
	data, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	if err == nil {
		_ = q.request(context.Background(), ocrText, data)
	}
}

func (q *ocrQueue) request(ctx context.Context, kind byte, data []byte) ocrResult {
	if len(data) == 0 || ctx.Err() != nil {
		return ocrResult{}
	}
	if kind == ocrTranslation {
		base := q.request(ctx, ocrBilingual, data)
		// Vision can spend tens of seconds compiling a language model.
		// Share one deadline across all retries for this capture.
		retry, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if len(base.Segments) > 0 {
			return refineEnglish(base, func(png []byte) ocrResult {
				return multilingualOCR.request(retry, ocrEnglish, png)
			})
		}
		return translationOCR(base, func(kind byte) ocrResult {
			return multilingualOCR.request(retry, kind, data)
		})
	}
	q.once.Do(func() {
		q.manual = make(chan ocrJob)
		q.background = make(chan ocrJob)
		go q.serve()
	})
	jobs := q.manual
	if kind == ocrFile {
		jobs = q.background
	}
	job := ocrJob{kind: kind, data: data, ctx: ctx, reply: make(chan ocrResult, 1)}
	select {
	case jobs <- job:
	case <-ctx.Done():
		return ocrResult{}
	}
	select {
	case result := <-job.reply:
		if (kind == ocrText || kind == ocrFile) && len(result.Segments) > 0 {
			retry, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			return refineEnglish(result, func(png []byte) ocrResult {
				return multilingualOCR.request(retry, ocrLatin, png)
			})
		}
		return result
	case <-ctx.Done():
		return ocrResult{}
	}
}

func (q *ocrQueue) serve() {
	var worker *ocrProcess
	var idle <-chan time.Time
	for {
		var job ocrJob
		// Drain interactive requests before accepting another gallery item.
		select {
		case job = <-q.manual:
		default:
			select {
			case job = <-q.manual:
			case job = <-q.background:
			case <-idle:
				worker.stop()
				worker = nil
				idle = nil
				continue
			}
		}
		if job.ctx.Err() != nil {
			continue
		}
		var result ocrResult
		for attempt := 0; attempt < 2; attempt++ {
			if worker == nil {
				var err error
				worker, err = startOCRProcess()
				if err != nil {
					break
				}
			}
			response, err := worker.execute(job)
			if err == nil {
				result = response
				break
			}
			worker.stop()
			worker = nil
			idle = nil
			if job.ctx.Err() != nil {
				break
			}
		}
		if worker != nil {
			idle = time.After(ocrIdleTimeout)
		}
		job.reply <- result
	}
}

type ocrProcess struct {
	cmd    *exec.Cmd
	input  io.WriteCloser
	output *json.Decoder
}

func startOCRProcess() (*ocrProcess, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, ocrWorkerArg)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return nil, err
	}
	return &ocrProcess{cmd: cmd, input: in, output: json.NewDecoder(out)}, nil
}

func (p *ocrProcess) stop() {
	p.input.Close()
	p.cmd.Process.Kill()
	p.cmd.Wait()
}

func (p *ocrProcess) execute(job ocrJob) (ocrResult, error) {
	// Bound both pipe writes and Vision work if the subprocess hangs.
	watchdog := time.AfterFunc(45*time.Second, func() { p.cmd.Process.Kill() })
	defer watchdog.Stop()
	var header [5]byte
	header[0] = job.kind
	binary.BigEndian.PutUint32(header[1:], uint32(len(job.data)))
	if _, err := p.input.Write(header[:]); err != nil {
		return ocrResult{}, err
	}
	if _, err := p.input.Write(job.data); err != nil {
		return ocrResult{}, err
	}
	var result ocrResult
	err := p.output.Decode(&result)
	return result, err
}

// The worker starts before any app windows, shortcut registration or history loading.
// Its only communication channel is the parent's pair of anonymous pipes.
func runOCRWorker() {
	input := bufio.NewReader(os.Stdin)
	output := json.NewEncoder(os.Stdout)
	var header [5]byte
	for {
		if _, err := io.ReadFull(input, header[:]); err != nil {
			return
		}
		size := binary.BigEndian.Uint32(header[1:])
		if size == 0 || size > 1<<30 {
			return
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(input, data); err != nil {
			return
		}
		if output.Encode(performOCR(header[0], data)) != nil {
			return
		}
	}
}

func performOCR(kind byte, data []byte) ocrResult {
	var text *C.char
	switch kind {
	case ocrBilingual, ocrAutomatic, ocrLatin, ocrEnglish, ocrText, ocrFile:
		mode := C.int(C.SNPTextBilingual)
		if kind == ocrAutomatic {
			mode = C.SNPTextAutomatic
		} else if kind == ocrLatin {
			mode = C.SNPTextLatin
		} else if kind == ocrEnglish {
			mode = C.SNPTextEnglish
		}
		var segments *C.char
		var output **C.char
		if kind == ocrBilingual {
			output = &segments
		}
		var confidence C.float
		if kind == ocrFile {
			path := C.CString(string(data))
			defer C.free(unsafe.Pointer(path))
			text = C.SNPCopyRecognizedRecentScreenshotText(path, &segments)
		} else {
			score := &confidence
			if kind == ocrText {
				score, output = nil, &segments
			}
			text = C.SNPCopyTranslationOCR(unsafe.Pointer(unsafe.SliceData(data)), C.size_t(len(data)), mode, score, output)
		}
		if text == nil {
			return ocrResult{}
		}
		defer C.free(unsafe.Pointer(text))
		result := ocrResult{OK: true, Text: C.GoString(text), Confidence: float32(confidence)}
		if segments != nil {
			defer C.free(unsafe.Pointer(segments))
			if json.Unmarshal([]byte(C.GoString(segments)), &result.Segments) != nil {
				result.Segments = nil
			}
		}
		return result
	case ocrRedact:
		regions, err := localRedactionFromPNG(data)
		return ocrResult{OK: err == nil, Regions: regions}
	default:
		return ocrResult{}
	}
}

func recognizeScreenshotText(png []byte) (string, bool) {
	result := localOCR.request(context.Background(), ocrText, png)
	return result.Text, result.OK
}

func recognizeRecentScreenshotText(path string) (string, bool) {
	result := localOCR.request(context.Background(), ocrFile, []byte(path))
	return result.Text, result.OK
}

//export SNPWorkerRecognizeSelection
func SNPWorkerRecognizeSelection(bytes unsafe.Pointer, size C.size_t) *C.char {
	text, ok := recognizeScreenshotText(unsafe.Slice((*byte)(bytes), int(size)))
	if !ok {
		return nil
	}
	return C.CString(text)
}

func containsCJK(text string) bool {
	return strings.IndexFunc(text, func(r rune) bool {
		return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
	}) >= 0
}

func translationOCR(base ocrResult, retry func(byte) ocrResult) ocrResult {
	// Revision 2 gave the corrupted Korean transcript ~0.6 and the
	// intact Japanese and mixed-language examples 1.0. This is a
	// retry threshold, not a probability of correct translation.
	const minimum = 0.7
	if !base.OK || base.Text == "" || base.Confidence < minimum {
		auto := retry(ocrAutomatic)
		if auto.OK && auto.Confidence >= minimum && (!containsCJK(base.Text) || containsCJK(auto.Text)) {
			return auto
		}
		return ocrResult{}
	}
	// Automatic Vision can erase Chinese negations at full confidence.
	if containsCJK(base.Text) {
		return base
	}
	// Leave clean ASCII prose on the fast path. Recheck unexpected
	// punctuation, non-ASCII letters and potentially joined CLI flags.
	if !strings.Contains(base.Text, "--") && strings.IndexFunc(base.Text, func(r rune) bool { return r > unicode.MaxASCII }) < 0 {
		return base
	}
	// Separate Latin recognition avoids full-width punctuation in code.
	latin := retry(ocrLatin)
	// A whole-image retry must not split URLs, filenames or literal double
	// hyphens. Allow only an isolated space insertion in a command.
	if strings.Contains(base.Text, "--") && !confirmedOptionSpace(base.Text, latin.Text) {
		return base
	}
	if latin.OK && latin.Confidence >= base.Confidence && translationTextCandidate(latin.Text) &&
		strings.Count(latin.Text, "\n") >= strings.Count(base.Text, "\n") {
		return latin
	}
	return base
}

var ambiguousAcronym = regexp.MustCompile(`\b[A-Z]{2,}l\b`)

const optionPattern = `[a-z][a-z0-9]*([ -][a-z][a-z0-9]*)+--[a-zA-Z][a-zA-Z0-9-]*`

var joinedOption = regexp.MustCompile("^" + optionPattern + "$")
var inlineOption = regexp.MustCompile(`(?:^| )(` + optionPattern + `)(?:[.,!?]?(?: |$))`)

func confirmedOptionSpace(original, candidate string) bool {
	if len(candidate) != len(original)+1 {
		return false
	}
	for _, m := range inlineOption.FindAllStringSubmatchIndex(original, -1) {
		i := m[2] + strings.Index(original[m[2]:m[3]], "--")
		if candidate[i] == ' ' && candidate[:i] == original[:i] && candidate[i+1:] == original[i:] {
			return true
		}
	}
	return false
}

// Accept only a single, corroborated glyph or spacing correction. No
// punctuation or other text from outside the crop may enter the transcript.
func safeEnglishCorrection(original, candidate string) bool {
	if len(candidate) == len(original)+1 && joinedOption.MatchString(original) {
		return candidate == strings.Replace(original, "--", " --", 1)
	}
	if len(candidate) != len(original) {
		return false
	}
	for _, loc := range ambiguousAcronym.FindAllStringIndex(original, -1) {
		i := loc[1] - 1
		if candidate[i] == 'I' && candidate[:i] == original[:i] && candidate[i+1:] == original[i+1:] {
			return true
		}
	}
	return false
}

func refineEnglish(base ocrResult, read func([]byte) ocrResult) ocrResult {
	// Work backwards so inserting a space cannot move a pending byte offset.
	for i := len(base.Segments) - 1; i >= 0; i-- {
		part := base.Segments[i]
		if part.Offset < 0 || part.Offset > len(base.Text) || !strings.HasPrefix(base.Text[part.Offset:], part.Text) {
			continue
		}
		if !ambiguousAcronym.MatchString(part.Text) && !joinedOption.MatchString(part.Text) {
			continue
		}
		local := read(part.PNG)
		if local.OK && local.Confidence >= 0.9 && safeEnglishCorrection(part.Text, local.Text) {
			base.Text = base.Text[:part.Offset] + local.Text + base.Text[part.Offset+len(part.Text):]
		}
	}
	base.Segments = nil
	return base
}
