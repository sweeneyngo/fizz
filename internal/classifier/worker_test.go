package classifier

import (
	"github.com/sweeneyngo/fizz/internal/domain"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestDecision(t *testing.T) {
	for _, tc := range []struct {
		p float64
		l domain.Label
	}{
		{0, domain.Review}, {.05, domain.Review}, {.89, domain.Review}, {.9, domain.Sensitive}, {1, domain.Sensitive},
	} {
		r, e := decision(tc.p)
		if e != nil || r.Label != tc.l || r.Risk == nil || *r.Risk != tc.p || r.Confidence != math.Max(tc.p, 1-tc.p) {
			t.Fatal(tc.p)
		}
	}
	for _, p := range []float64{-1, 1.1, math.NaN(), math.Inf(1)} {
		r, e := decision(p)
		if e == nil || r.Label != domain.Review {
			t.Fatal("invalid score")
		}
	}
}
func TestMissingWorker(t *testing.T) {
	w, e := Open(t.TempDir())
	if e == nil {
		t.Fatal("missing worker")
	}
	r, e := w.Predict(image.NewGray(image.Rect(0, 0, 1, 1)))
	if e == nil || r.Label != domain.Review {
		t.Fatal("unavailable classified")
	}
	w.Close()
}
func TestLocalWorker(t *testing.T) {
	dir := os.Getenv("FIZZ_MODEL_DIR")
	if dir == "" {
		t.Skip("model not installed")
	}
	alias := filepath.Join(t.TempDir(), "linked-model")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	w, e := Open(alias)
	if e != nil {
		t.Fatal(e)
	}
	defer w.Close()
	im := image.NewGray(image.Rect(0, 0, 80, 80))
	r, e := w.Predict(im)
	if e != nil || r.Model != Version || r.Confidence < .5 {
		t.Fatal(r, e)
	}
	if e = w.cmd.Process.Kill(); e != nil {
		t.Fatal(e)
	}
	if r, e = w.Predict(im); e == nil || r.Label != domain.Review || w.Version() == Version {
		t.Fatal("dead worker classified")
	}
}

func TestCorruptWeights(t *testing.T) {
	dir := os.Getenv("FIZZ_MODEL_DIR")
	if dir == "" {
		t.Skip("model not installed")
	}
	tmp := t.TempDir()
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		b, e := os.ReadFile(filepath.Join(dir, f.Name()))
		if e != nil {
			t.Fatal(e)
		}
		if f.Name() == "model.onnx" {
			b[0] ^= 1
		}
		if e = os.WriteFile(filepath.Join(tmp, f.Name()), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	w, e := Open(tmp)
	defer w.Close()
	if e == nil {
		t.Fatal("corrupt weights loaded")
	}
}

// Synthetic scenes check repeatability and preprocessing, not model accuracy.
func TestBenignScenes(t *testing.T) {
	dir := os.Getenv("FIZZ_MODEL_DIR")
	if dir == "" {
		t.Skip("model not installed")
	}
	w, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	counts := map[domain.Label]int{}
	for _, size := range []image.Point{{96, 192}, {224, 224}, {320, 180}} {
		for _, alpha := range []uint8{255, 128} {
			for _, light := range []uint8{60, 160, 220} {
				im := image.NewNRGBA(image.Rect(0, 0, size.X, size.Y))
				for y := 0; y < size.Y; y++ {
					for x := 0; x < size.X; x++ {
						c := color.NRGBA{light / 2, light, 220, alpha}
						if y > size.Y/2+(x%32)/2 {
							c = color.NRGBA{25, light, 55, alpha}
						}
						if dx, dy := x-size.X/3, y-size.Y/4; dx*dx+dy*dy < 225 {
							c = color.NRGBA{255, 220, 85, alpha}
						}
						im.SetNRGBA(x, y, c)
					}
				}
				a, e := w.Predict(im)
				if e != nil || a.Risk == nil || a.Model != Version {
					t.Fatal("prediction", e)
				}
				b, e := w.Predict(im)
				if e != nil || b.Risk == nil || a.Label != b.Label || math.Abs(*a.Risk-*b.Risk) > 1e-6 {
					t.Fatal("inconsistent repeat", e)
				}
				if a.Label == domain.Safe {
					t.Fatal("classifier marked media SFW")
				}
				counts[a.Label]++
			}
		}
	}
	t.Logf("18 synthetic landscapes, two passes each: %v", counts)
}
