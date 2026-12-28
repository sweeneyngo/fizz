package classifier

import (
	"github.com/sweeneyngo/fizz/internal/domain"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

func TestBatch(t *testing.T) {
	samples := os.Getenv("FIZZ_BENIGN_BATCH")
	if samples == "" {
		t.Skip("optional local benchmark")
	}
	m, e := Open(os.Getenv("FIZZ_MODEL_DIR"))
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	files, e := filepath.Glob(filepath.Join(samples, "*.png"))
	if e != nil || len(files) == 0 {
		t.Fatal("no sample files")
	}
	counts := map[domain.Label]int{}
	var ms []float64
	for i, file := range files {
		f, e := os.Open(file)
		if e != nil {
			t.Fatal(e)
		}
		im, e := png.Decode(f)
		f.Close()
		if e != nil {
			t.Fatal(e)
		}
		if i == 0 {
			if _, e = m.Predict(im); e != nil {
				t.Fatal(e)
			}
		}
		start := time.Now()
		r, e := m.Predict(im)
		if e != nil {
			t.Fatal(e)
		}
		latency := float64(time.Since(start)) / 1e6
		ms = append(ms, latency)
		counts[r.Label]++
		t.Logf("%02d %s %.6f %.2fms", i+1, r.Label, r.Confidence, latency)
	}
	sort.Float64s(ms)
	t.Logf("%v median %.2f ms p95 %.2f ms", counts, (ms[(len(ms)-1)/2]+ms[len(ms)/2])/2, ms[(95*len(ms)+99)/100-1])
}
