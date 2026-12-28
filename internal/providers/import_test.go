package providers

import (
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
