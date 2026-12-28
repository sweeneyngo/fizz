// Package classifier hosts the pinned CPU-only Marqo INT8 model.
package classifier

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"

	"github.com/sweeneyngo/fizz/internal/domain"
	scale "golang.org/x/image/draw"
)

const (
	Version     = "marqo-int8-8a2d1b7/t1"
	side        = 384
	modelHash   = "20cc99a8986320972273253325975203f2a647ca0010a1ac9c869a0dbb9eb77d"
	runtimeHash = "51c5a25a3dfafd74f62f403e6e0dc7881d97c0e627c703a4d9548c5677abc8fd"
)

var ErrUnavailable = errors.New("classifier unavailable")

type Model interface {
	Predict(image.Image) (domain.Result, error)
	Version() string
	Close()
}

func verified(path, want string) ([]byte, error) {
	info, e := os.Stat(path)
	if e != nil || !info.Mode().IsRegular() || info.Size() > 64<<20 {
		return nil, ErrUnavailable
	}
	b, e := os.ReadFile(path)
	if e != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != want {
		return nil, ErrUnavailable
	}
	return b, nil
}

// The export has two logits ordered [NSFW, SFW].
func decision(risk, safe float32) (domain.Result, error) {
	r := domain.Result{Model: Version, Label: domain.Review}
	a, b := float64(risk), float64(safe)
	if math.IsNaN(a) || math.IsNaN(b) || math.IsInf(a, 0) || math.IsInf(b, 0) {
		return r, ErrUnavailable
	}
	p := 1 / (1 + math.Exp(b-a))
	r.Confidence = math.Max(p, 1-p)
	switch {
	case p <= .05:
		r.Label = domain.Safe
	case p >= .90:
		r.Label = domain.Sensitive
	}
	return r, nil
}
func prepare(src image.Image, dst []float32) error {
	if src == nil || src.Bounds().Empty() || src.Bounds().Dx() > 4096 || src.Bounds().Dy() > 4096 {
		return ErrUnavailable
	}
	canvas := image.NewRGBA(image.Rect(0, 0, side, side))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	scale.CatmullRom.Scale(canvas, canvas.Bounds(), src, src.Bounds(), draw.Over, nil)
	for i := 0; i < side*side; i++ {
		for ch := 0; ch < 3; ch++ {
			dst[ch*side*side+i] = float32(canvas.Pix[i*4+ch])/127.5 - 1
		}
	}
	return nil
}
