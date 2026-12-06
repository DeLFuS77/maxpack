// SPDX-License-Identifier: GPL-3.0-or-later

// Command icon makes the icons of MaxPack from its drawing, build/icon/art.png: build/icon/maxpack.svg
// (the same drawing as the console's ps5/icon.svg) at 1024 x 1024, full bleed. Here the drawing is put
// in a rounded square with a margin around it, as the icons of macOS are, and averaged down to each
// size. It uses only the standard library, so the program of the window depends on nothing for it:
//
//	go run ./build/icon            (from gui/, writes build/appicon.png, build/appicon.ico,
//	                                build/linux/maxpack.png and frontend/img/maxpack.png)
//
// art.png is made from the SVG by a browser (a screenshot of it at device scale 4, 2048 px wide, halved
// with a 2 x 2 average), which draws its gradients and filters smooth.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

const (
	// the PNG is 1024 px; the square has a margin around it, as the icons of macOS have
	pngSize = 1024
	margin  = 64.0 / 1024
	corner  = 0.225 * (1 - 2*margin)
	sub     = 4 // samples per side of a pixel, for the smooth edge of the square
)

// the sizes of the Windows icon
var icoSizes = []int{16, 32, 48, 64, 256}

func main() {
	dir := flag.String("dir", "build", "the build folder, where the icons are written")
	artPath := flag.String("art", filepath.Join("build", "icon", "art.png"), "the drawing, full bleed")
	page := flag.String("page", filepath.Join("frontend", "img", "maxpack.png"), "the icon of the window's page, in its menu")
	flag.Parse()
	art, err := loadArt(*artPath)
	if err != nil {
		fail(err)
	}
	writePNG(filepath.Join(*dir, "appicon.png"), render(art, pngSize))
	if err := os.WriteFile(filepath.Join(*dir, "appicon.ico"), icon(art), 0o644); err != nil {
		fail(err)
	}
	// the icon of the menu of Linux, at the size install.sh puts it for
	writePNG(filepath.Join(*dir, "linux", "maxpack.png"), render(art, 256))
	// the page shows it 40 px wide: 96 px is sharp on a screen at 2x or more
	writePNG(*page, render(art, 96))
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "icon:", err)
	os.Exit(1)
}

func writePNG(path string, img image.Image) {
	var encoded bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&encoded, img); err != nil {
		fail(err)
	}
	if err := os.WriteFile(path, encoded.Bytes(), 0o644); err != nil {
		fail(err)
	}
}

// loadArt reads the drawing as RGBA, so its pixels are read without an interface call each.
func loadArt(path string) (*image.RGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	src, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	art := image.NewRGBA(image.Rect(0, 0, src.Bounds().Dx(), src.Bounds().Dy()))
	draw.Draw(art, art.Bounds(), src, src.Bounds().Min, draw.Src)
	return art, nil
}

// render draws the icon n pixels wide: each pixel of the square is the mean of the part of the drawing
// under it, and the square's edge and corners are smoothed with sub x sub samples.
func render(art *image.RGBA, n int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	aw, ah := float64(art.Rect.Dx()), float64(art.Rect.Dy())
	lo, side := margin*float64(n), (1-2*margin)*float64(n) // the square, in pixels of the icon
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var in float64
			for sy := 0; sy < sub; sy++ {
				for sx := 0; sx < sub; sx++ {
					if inSquare((float64(x)+(float64(sx)+0.5)/sub)/float64(n), (float64(y)+(float64(sy)+0.5)/sub)/float64(n)) {
						in++
					}
				}
			}
			if in == 0 {
				continue
			}
			c := area(art, (float64(x)-lo)/side*aw, (float64(y)-lo)/side*ah, (float64(x+1)-lo)/side*aw, (float64(y+1)-lo)/side*ah)
			c.A = uint8(math.Round(255 * in / (sub * sub)))
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

// area is the mean colour of the drawing over the box [x0, x1) x [y0, y1), in its pixels: each pixel
// weighs as much as the box covers of it, and what falls outside the drawing does not count.
func area(art *image.RGBA, x0, y0, x1, y1 float64) color.NRGBA {
	var r, g, b, weight float64
	for j := int(math.Floor(y0)); float64(j) < y1; j++ {
		wy := math.Min(y1, float64(j+1)) - math.Max(y0, float64(j))
		if wy <= 0 || j < 0 || j >= art.Rect.Dy() {
			continue
		}
		for i := int(math.Floor(x0)); float64(i) < x1; i++ {
			wx := math.Min(x1, float64(i+1)) - math.Max(x0, float64(i))
			if wx <= 0 || i < 0 || i >= art.Rect.Dx() {
				continue
			}
			p := art.PixOffset(i, j)
			w := wx * wy
			r += float64(art.Pix[p]) * w
			g += float64(art.Pix[p+1]) * w
			b += float64(art.Pix[p+2]) * w
			weight += w
		}
	}
	if weight == 0 {
		return color.NRGBA{}
	}
	return color.NRGBA{R: uint8(math.Round(r / weight)), G: uint8(math.Round(g / weight)), B: uint8(math.Round(b / weight))}
}

// icon is the Windows icon: the same drawing at several sizes, as bitmaps (what the installer
// maker and the resources of a program take everywhere).
func icon(art *image.RGBA) []byte {
	var head, body bytes.Buffer
	le := binary.LittleEndian
	binary.Write(&head, le, [3]uint16{0, 1, uint16(len(icoSizes))})
	offset := 6 + 16*len(icoSizes)
	for _, n := range icoSizes {
		var dib bytes.Buffer
		binary.Write(&dib, le, struct {
			Size          uint32
			Width, Height int32
			Planes, Bits  uint16
			Compression   uint32
			ImageSize     uint32
			X, Y          int32
			Used, Needed  uint32
		}{40, int32(n), int32(2 * n), 1, 32, 0, uint32(4 * n * n), 0, 0, 0, 0})
		img := render(art, n)
		for y := n - 1; y >= 0; y-- { // bottom up, as BGRA
			for x := 0; x < n; x++ {
				c := img.NRGBAAt(x, y)
				dib.Write([]byte{c.B, c.G, c.R, c.A})
			}
		}
		dib.Write(make([]byte, ((n+31)/32*4)*n)) // the mask: all opaque, the alpha rules
		width := byte(n)
		if n >= 256 {
			width = 0
		}
		head.Write([]byte{width, width, 0, 0})
		binary.Write(&head, le, [2]uint16{1, 32})
		binary.Write(&head, le, [2]uint32{uint32(dib.Len()), uint32(offset)})
		offset += dib.Len()
		body.Write(dib.Bytes())
	}
	return append(head.Bytes(), body.Bytes()...)
}

// inSquare tells whether the point (in 0..1) is inside the rounded square.
func inSquare(x, y float64) bool {
	lo, hi := margin, 1-margin
	if x < lo || x > hi || y < lo || y > hi {
		return false
	}
	// the distance to the nearest corner centre, when the point is in a corner block
	cx := math.Min(math.Max(x, lo+corner), hi-corner)
	cy := math.Min(math.Max(y, lo+corner), hi-corner)
	return math.Hypot(x-cx, y-cy) <= corner
}
