package providers

import (
	"bytes"
	. "github.com/sweeneyngo/fizz/internal/domain"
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
