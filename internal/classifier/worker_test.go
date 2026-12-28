package classifier

import (
	"github.com/sweeneyngo/fizz/internal/domain"
	"image"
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
		{0, domain.Safe}, {.05, domain.Safe}, {.051, domain.Review}, {.89, domain.Review}, {.9, domain.Sensitive}, {1, domain.Sensitive},
	} {
		r, e := decision(tc.p)
		if e != nil || r.Label != tc.l {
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
		if f.Name() == "mobilenet_v2_mid.bin" {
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
