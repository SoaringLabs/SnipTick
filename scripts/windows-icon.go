//go:build ignore

// Placing the original SnipTick artwork in every standard Windows icon
// size keeps Explorer, Alt-Tab and the installer crisp at fractional DPI.
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"

	"golang.org/x/image/draw"
)

func main() {
	if len(os.Args) != 3 {
		panic("usage: go run scripts/windows-icon.go source.png output.ico")
	}
	input, err := os.Open(os.Args[1])
	check(err)
	src, err := png.Decode(input)
	check(err)
	check(input.Close())
	if src.Bounds().Dx() != src.Bounds().Dy() || src.Bounds().Dx() < 256 {
		panic("need square source at least 256 px wide")
	}
	sizes := []int{16, 20, 24, 32, 40, 48, 64, 96, 128, 256}
	var header, body bytes.Buffer
	le := binary.LittleEndian
	check(binary.Write(&header, le, [3]uint16{0, 1, uint16(len(sizes))}))
	for _, size := range sizes {
		dst := image.NewRGBA(image.Rect(0, 0, size, size))
		draw.CatmullRom.Scale(dst, dst.Rect, src, src.Bounds(), draw.Src, nil)
		start := body.Len()
		if size == 256 {
			check(png.Encode(&body, dst))
		} else {
			// Older shell surfaces and NSIS read bottom-up BGRA and a separate
			// monochrome AND mask. The color channels are straight alpha in ICO.
			maskStride := ((size + 31) / 32) * 4
			mask := make([]byte, size*maskStride)
			check(binary.Write(&body, le, [10]uint32{40, uint32(size), uint32(size * 2), 32<<16 | 1, 0, uint32(4 * size * size), 0, 0, 0, 0}))
			for row := 0; row < size; row++ {
				for col := 0; col < size; col++ {
					px := color.NRGBAModel.Convert(dst.RGBAAt(col, size-row-1)).(color.NRGBA)
					body.Write([]byte{px.B, px.G, px.R, px.A})
					if px.A == 0 {
						mask[row*maskStride+col/8] |= 128 >> uint(col%8)
					}
				}
			}
			body.Write(mask)
		}
		header.Write([]byte{byte(size), byte(size), 0, 0, 1, 0, 32, 0})
		check(binary.Write(&header, le, [2]uint32{uint32(body.Len() - start), uint32(6 + 16*len(sizes) + start)}))
	}
	check(os.WriteFile(os.Args[2], append(header.Bytes(), body.Bytes()...), 0644))
}
func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
