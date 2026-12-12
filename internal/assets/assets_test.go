package assets

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestEmbeddedPNGs(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		w, h int
	}{
		{"AppIconPNG", AppIconPNG, 1024, 1024},
		{"LogoPNG", LogoPNG, 128, 128},
		{"WindowIconPNG", WindowIconPNG, 64, 64},
		{"TrayIconPNG", TrayIconPNG, 32, 32},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if len(tc.data) == 0 {
				t.Fatalf("%s is empty", tc.name)
			}
			img, err := png.Decode(bytes.NewReader(tc.data))
			if err != nil {
				t.Fatalf("%s decode failed: %v", tc.name, err)
			}
			b := img.Bounds()
			if b.Dx() != tc.w || b.Dy() != tc.h {
				t.Fatalf("%s dimensions = %dx%d, want %dx%d", tc.name, b.Dx(), b.Dy(), tc.w, tc.h)
			}
			for _, pt := range [][2]int{
				{b.Min.X, b.Min.Y},
				{b.Max.X - 1, b.Min.Y},
				{b.Min.X, b.Max.Y - 1},
				{b.Max.X - 1, b.Max.Y - 1},
			} {
				if _, _, _, a := img.At(pt[0], pt[1]).RGBA(); a != 0 {
					t.Fatalf("%s corner (%d,%d) alpha = %d, want transparent (0)", tc.name, pt[0], pt[1], a)
				}
			}
			cx, cy := b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/2
			if _, _, _, a := img.At(cx, cy).RGBA(); a != 0xffff {
				t.Fatalf("%s center (%d,%d) alpha = %d, want opaque (65535)", tc.name, cx, cy, a)
			}
		})
	}
}

func TestAppIconMatchesResourceFile(t *testing.T) {
	diskBytes, err := os.ReadFile(filepath.Join("..", "..", "resources", "icon.png"))
	if err != nil {
		t.Fatalf("read resources/icon.png: %v", err)
	}
	if !bytes.Equal(AppIconPNG, diskBytes) {
		t.Fatal("AppIconPNG differs from resources/icon.png")
	}
}

func TestEmbeddedSVGs(t *testing.T) {
	logo, err := ui.ParseSVG([]byte(LogoSVG))
	if err != nil {
		t.Fatalf("ParseSVG(LogoSVG) failed: %v", err)
	}
	if w, h := logo.Size(); w != 128 || h != 128 {
		t.Fatalf("LogoSVG size = %vx%v, want 128x128", w, h)
	}
	if unsupported := logo.Unsupported(); len(unsupported) > 0 {
		t.Fatalf("LogoSVG has unsupported SVG features: %v", unsupported)
	}
	if img := logo.Image(64, 64, nil); img.RGBAAt(32, 32).A == 0 {
		t.Fatal("LogoSVG rendered transparent center")
	}

	mark, err := ui.ParseSVG([]byte(LogoMarkSVG))
	if err != nil {
		t.Fatalf("ParseSVG(LogoMarkSVG) failed: %v", err)
	}
	if w, h := mark.Size(); w != 24 || h != 24 {
		t.Fatalf("LogoMarkSVG size = %vx%v, want 24x24", w, h)
	}
	if unsupported := mark.Unsupported(); len(unsupported) > 0 {
		t.Fatalf("LogoMarkSVG has unsupported SVG features: %v", unsupported)
	}
	ink := color.NRGBA{R: 15, G: 23, B: 42, A: 255}
	if img := mark.Image(24, 24, ink); !hasOpaqueColor(img, ink) {
		t.Fatal("LogoMarkSVG rendered no opaque pixels in currentColor")
	}

	wordmark, err := ui.ParseSVG([]byte(WordmarkSVG))
	if err != nil {
		t.Fatalf("ParseSVG(WordmarkSVG) failed: %v", err)
	}
	if w, h := wordmark.Size(); w != 168 || h != 56 {
		t.Fatalf("WordmarkSVG size = %vx%v, want 168x56", w, h)
	}
	if unsupported := wordmark.Unsupported(); len(unsupported) > 0 {
		t.Fatalf("WordmarkSVG has unsupported SVG features: %v", unsupported)
	}
	if img := wordmark.Image(168, 56, ink); !hasOpaqueColor(img, ink) {
		t.Fatal("WordmarkSVG rendered no opaque pixels in currentColor")
	}
}

func hasOpaqueColor(img interface {
	Bounds() image.Rectangle
	RGBAAt(x, y int) color.RGBA
}, want color.NRGBA) bool {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if c.A == 255 && c.R == want.R && c.G == want.G && c.B == want.B {
				return true
			}
		}
	}
	return false
}
