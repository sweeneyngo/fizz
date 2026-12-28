package providers

import (
	. "github.com/sweeneyngo/fizz/internal/domain"
	"os/exec"
	"testing"
	"time"
)

func TestSilentVideo(t *testing.T) {
	if _, e := exec.LookPath("ffmpeg"); e != nil {
		t.Skip("ffmpeg unavailable")
	}
	b, e := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=green:s=64x64:r=1:d=1", "-f", "lavfi", "-i", "color=red:s=64x64:r=1:d=1", "-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0", "-an", "-c:v", "mpeg4", "-movflags", "frag_keyframe+empty_moov", "-f", "mp4", "pipe:1").Output()
	if e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		data  []byte
		limit int
		want  Label
	}{{b, 2, Sensitive}, {b, 1, Review}, {b[:len(b)/2], 2, Review}} {
		if got := ClassifyVideo(Mock{}, tc.data, tc.limit, 3*time.Second); got.Label != tc.want {
			t.Errorf("got %v want %s", got, tc.want)
		}
	}
}
