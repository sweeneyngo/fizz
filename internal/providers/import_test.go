package providers

import (
	"bytes"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestResizedJPEG(t *testing.T) {
	if _, e := exec.LookPath("ffmpeg"); e != nil {
		t.Skip("requires ffmpeg")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "test.png")
	small := filepath.Join(dir, "small.jpg")
	if exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=480x320", "-frames:v", "1", file).Run() != nil || exec.Command("ffmpeg", "-loglevel", "error", "-i", file, "-vf", "scale=240:160", small).Run() != nil {
		t.Fatal("generate patterns")
	}
	inspect := func(path string) *ImportInfo {
		b, _ := os.ReadFile(path)
		_, v, e := Inspect(Mock{}, b)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	if d := Similarity(inspect(file), inspect(small)); d > 6 {
		t.Fatal("resize missed", d)
	}
}

func TestTailIndexMovie(t *testing.T) {
	if _, e := exec.LookPath("ffmpeg"); e != nil {
		t.Skip("requires ffmpeg")
	}
	help, _ := exec.Command("ffmpeg", "-hide_banner", "-h", "protocol=fd").CombinedOutput()
	if !bytes.Contains(help, []byte("fd AVOptions")) {
		t.Skip("requires FFmpeg fd support")
	}
	path := filepath.Join(t.TempDir(), "tail.mp4")
	if exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=640x480:rate=8:duration=2", "-c:v", "mpeg4", "-threads", "1", path).Run() != nil {
		t.Fatal("generate MP4")
	}
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = Inspect(Mock{}, b); e != nil {
		t.Fatal("MP4 index at end", e)
	}
}

type timeline struct {
	n    int
	risk float64
}

func (*timeline) Version() string { return "timeline" }
func (c *timeline) Predict(_ image.Image) (Result, error) {
	c.n++
	p := 0.01
	if c.n >= 3 {
		p = c.risk
	}
	return Result{Risk: &p, Model: c.Version()}, nil
}
func TestTimeline(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("needs ffmpeg")
	}
	path := filepath.Join(t.TempDir(), "clip.mp4")
	if exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=96x96:rate=10:duration=6", "-c:v", "mpeg4", "-threads", "1", "-movflags", "+faststart", path).Run() != nil {
		t.Fatal("fixture")
	}
	data, _ := os.ReadFile(path)
	c := &timeline{risk: .97}
	f, _, err := Inspect(c, data)
	if err != nil || f.Risk != nil || c.n != 0 {
		t.Fatal("manual import cap")
	}
	f, sampled, err := InspectTimeline(c, data, 6000)
	if err != nil || f.Risk == nil || *f.Risk != .97 || !sampled || c.n < 3 {
		t.Fatal("missed late risk", err, c.n)
	}
	c.n = 0
	_, sampled, err = InspectTimeline(c, data, 600000)
	if err != nil || !sampled || c.n == 0 {
		t.Fatal("long duration", err, c.n)
	}
}
