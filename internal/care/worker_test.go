package care

import (
	"bytes"
	"image"
	"image/jpeg"
	"testing"
)

func TestPhotoDimensions(t *testing.T) {
	for _, size := range []image.Point{{X: 12001, Y: 1}, {X: 6000, Y: 5400}, {X: 4000, Y: 3000}} {
		// A minimal JPEG frame lets us test admission without allocating the full raster.
		var data bytes.Buffer
		if err := jpeg.Encode(&data, image.NewGray(image.Rect(0, 0, 1, 1)), nil); err != nil {
			t.Fatal(err)
		}
		raw := data.Bytes()
		pos := bytes.Index(raw, []byte{0xff, 0xc0})
		if pos < 0 {
			t.Fatal("missing frame")
		}
		raw[pos+5], raw[pos+6] = byte(size.Y>>8), byte(size.Y)
		raw[pos+7], raw[pos+8] = byte(size.X>>8), byte(size.X)
		if got := checkPhoto(raw); (got == nil) != (size.X == 4000) {
			t.Fatalf("dimensions %v: %v", size, got)
		}
	}
}

func BenchmarkPhoto12MP(b *testing.B) {
	src := image.NewGray(image.Rect(0, 0, 4000, 3000))
	for i := range src.Pix {
		src.Pix[i] = byte((i%4000)/16 + (i/4000)/20)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, src, &jpeg.Options{Quality: 92}); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		p, err := processPhoto(buf.Bytes())
		if err != nil {
			b.Fatal(err)
		}
		if p.width != 2560 || p.height != 1920 {
			b.Fatal("unexpected display dimensions")
		}
		b.ReportMetric(float64(len(p.photo)+len(p.thumb)), "stored-bytes/op")
	}
}
