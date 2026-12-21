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
	"sync"
	"time"
	"unsafe"
)

const (
	ocrWorkerArg        = "--local-ocr-worker"
	ocrIdleTimeout      = 10 * time.Second
	ocrText        byte = iota
	ocrFile
	ocrRedact
)

type ocrResult struct {
	OK      bool
	Text    string
	Regions []redactionCandidate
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

var localOCR ocrQueue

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
	case ocrRedact:
		regions, err := localRedactionFromPNG(data)
		return ocrResult{OK: err == nil, Regions: regions}
	case ocrFile:
		path := C.CString(string(data))
		defer C.free(unsafe.Pointer(path))
		text = C.SNPCopyRecognizedRecentScreenshotText(path)
	case ocrText:
		text = C.SNPCopyRecognizedScreenshotText(unsafe.Pointer(unsafe.SliceData(data)), C.size_t(len(data)))
	}
	if text == nil {
		return ocrResult{}
	}
	defer C.free(unsafe.Pointer(text))
	return ocrResult{OK: true, Text: C.GoString(text)}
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
