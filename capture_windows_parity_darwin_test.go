//go:build darwin && !ios && !sniptick_release

package main

import (
	"bytes"
	"image"
	"testing"
	"time"

	"sniptick/internal/capture"
)

// Decode the Windows encoder's output with the same independent decoder
// and chunk validator that accept our AppKit captures.
func TestWindowsExportImageIO(t *testing.T) {
	const w, h = 1921, 1081
	src := image.NewRGBA(image.Rect(0, 0, w+19, h+3))
	for i := 0; i < len(src.Pix); i += 4 {
		src.Pix[i], src.Pix[i+1], src.Pix[i+2], src.Pix[i+3] = byte(i/4), byte(i/16), byte(i/src.Stride), 255
	}
	data, err := capture.Encode(src.SubImage(image.Rect(9, 1, w+9, h+1)))
	if err != nil {
		t.Fatal(err)
	}
	info := verifyPNGStructure(t, data, w, h)
	if !bytes.Equal(info.chunks["sRGB"], []byte{0}) || info.colorType != 2 || !testVerifyImageIODecodesPNG(data, w, h) {
		t.Fatal("Windows PNG failed ImageIO or sRGB validation")
	}
}

func TestDeviceSyncMacScreenshotToWindowsBitmap(t *testing.T) {
	hub := newMemDiscoveryHub()
	mac := newTestSyncNode(t, hub, "画室 Mac", deviceIconLaptop, true, nil, nil)
	pc := newTestSyncNode(t, hub, "Office PC", deviceIconIMac, true, nil, nil)
	pairNodes(t, mac, pc)
	sender := snipTick{deviceSync: &deviceSyncController{engine: mac.engine}}
	const w, h = 640, 480
	for kind := range 2 {
		// AppKit's opaque sRGB and translucent Display P3 screenshot fixtures.
		data := testCopyPNG(kind, w, h)
		sender.notifySyncedScreenshot(data)
		waitForCondition(t, 2*time.Second, "screenshot on the paired PC", func() bool {
			return len(pc.clipboard.snapshotEvents()) == kind+1
		})
		got := pc.clipboard.snapshotEvents()[kind]
		if got.kind != syncContentPNG || !bytes.Equal(got.data, data) {
			t.Fatal("sync changed the original PNG")
		}
		bitmap := capture.DecodeClipboardPNG(got.data)
		dib := make([]byte, 40+w*h*4)
		if bitmap == nil || bitmap.Bounds() != image.Rect(0, 0, w, h) || !capture.DIB(dib, bitmap) {
			t.Fatal("could not prepare a full-resolution Windows clipboard bitmap")
		}
		pixel := func(x, y int) []byte {
			i := 40 + 4*((h-1-y)*w+x)
			return dib[i : i+4]
		}
		if kind == 0 {
			if got := pixel(1, 2); !bytes.Equal(got, []byte{37, 11, 13, 255}) {
				t.Fatalf("incorrect bottom-up BGRA pixel %v", got)
			}
		} else {
			if got := pixel(1, 1); !bytes.Equal(got, []byte{255, 255, 255, 255}) {
				t.Fatalf("transparent window corner on opaque clipboard bitmap = %v, want white", got)
			}
			// Premultiplied (R=200,G=100,B=50,A=128) unpremultiplies to (199,100,50,128)
			// in PNG and composites over white to opaque BGRA (152,177,227,255).
			if got := pixel(5, 5); !bytes.Equal(got, []byte{152, 177, 227, 255}) {
				t.Fatalf("translucent pixel (5,5) on opaque clipboard bitmap = %v, want [152 177 227 255]", got)
			}
		}
	}
}
