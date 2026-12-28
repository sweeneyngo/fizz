package providers

import (
	"bytes"
	"context"
	"fmt"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"image"
	"os/exec"
	"time"
)

// ClassifyVideo is restricted to small, silent fixture MP4s. Decode at most
// one frame past the limit so longer clips cannot pass based on a prefix.
func ClassifyVideo(c Classifier, data []byte, limit int, timeout time.Duration) Result {
	unknown := Result{Label: Review}
	if c != nil {
		unknown.Model = c.Version()
	}
	if c == nil || len(data) < 12 || len(data) > 1<<20 || limit < 1 || limit > 32 || timeout <= 0 || timeout > 5*time.Second {
		return unknown
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return classifyMP4(ctx, c, data, limit, unknown)
}
func classifyMP4(ctx context.Context, c Classifier, data []byte, limit int, unknown Result) Result {
	const side = 224
	const frameSize = side * side * 4
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-xerror", "-max_alloc", "16777216", "-protocol_whitelist", "pipe", "-threads", "1", "-f", "mov", "-i", "pipe:0", "-map", "0:v:0", "-an", "-sn", "-dn", "-vf", "scale=224:224", "-fps_mode", "passthrough", "-frames:v", fmt.Sprint(limit+1), "-threads", "1", "-pix_fmt", "rgba", "-f", "rawvideo", "pipe:1")
	cmd.Env = []string{"LC_ALL=C"}
	cmd.Stdin = bytes.NewReader(data)
	raw, e := cmd.Output()
	if e != nil || len(raw) == 0 || len(raw)%frameSize != 0 || len(raw) > limit*frameSize {
		return unknown
	}
	var result Result
	for len(raw) > 0 {
		im := &image.RGBA{Pix: raw[:frameSize], Stride: side * 4, Rect: image.Rect(0, 0, side, side)}
		r, e := c.Predict(im)
		if e != nil || ctx.Err() != nil || r.Model != unknown.Model {
			return unknown
		}
		result = combine(result, r)
		raw = raw[frameSize:]
	}
	return result
}
