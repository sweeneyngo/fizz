package providers

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	_ "image/jpeg"
	"math/bits"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"time"

	. "github.com/sweeneyngo/fizz/internal/domain"
)

var badMedia = errors.New("expected a complete JPEG, PNG, GIF or MP4 up to 128 MiB")

// Compare a coarse horizontal gradient and mean RGB. This only suggests a
// review candidate. Only the full content checksum can suppress an import.
func fingerprint(im image.Image) *ImportInfo {
	b := im.Bounds()
	v := new(ImportInfo)
	for y := 0; y < 8; y++ {
		var prev int
		for x := 0; x < 9; x++ {
			var rgb [3]int
			for yy := 0; yy < 8; yy++ {
				for xx := 0; xx < 8; xx++ {
					p := color.NRGBAModel.Convert(im.At(b.Min.X+(16*x+2*xx+1)*b.Dx()/144, b.Min.Y+(16*y+2*yy+1)*b.Dy()/128)).(color.NRGBA)
					rgb[0] += int(p.R)
					rgb[1] += int(p.G)
					rgb[2] += int(p.B)
				}
			}
			for n := range rgb {
				rgb[n] /= 64
				v.Color[n] += rgb[n]
			}
			l := 3*rgb[0] + 6*rgb[1] + rgb[2]
			if x > 0 && l > prev+20 {
				v.Fingerprint |= 1 << uint(y*8+x-1)
			}
			prev = l
		}
	}
	for i := range v.Color {
		v.Color[i] /= 72
	}
	return v
}
func Similarity(a, b *ImportInfo) int {
	for n, v := range a.Color {
		if d := v - b.Color[n]; d > 24 || d < -24 {
			return 65
		}
	}
	return bits.OnesCount64(a.Fingerprint ^ b.Fingerprint)
}

// Decode only the named demuxer from stdin. Bound the decoder's time, frame
// count and output size. Never classify a partial sequence as safe.
func Inspect(c Classifier, data []byte) (Attachment, *ImportInfo, error) {
	return inspect(c, data, 0)
}

// InspectTimeline samples long MP4s for positive evidence of sensitivity.
// The caller must never clear a sampled clip as safe.
func InspectTimeline(c Classifier, data []byte, durationMS int64) (Attachment, bool, error) {
	f, _, e := Inspect(c, data)
	if e != nil || f.MIME != "video/mp4" || f.Risk != nil {
		return f, false, e
	}
	f, _, e = inspect(c, data, max(2, int(durationMS/150000)+1))
	return f, true, e
}
func inspect(c Classifier, data []byte, interval int) (Attachment, *ImportInfo, error) {
	f := Attachment{ID: "1", Result: Result{Label: Review, Model: c.Version()}}
	if len(data) < 12 || len(data) > MaxImport {
		return f, nil, badMedia
	}
	format := ""
	switch {
	case string(data[4:8]) == "ftyp":
		f.MIME = "video/mp4"
		format = "mov"
	default:
		cfg, kind, e := image.DecodeConfig(bytes.NewReader(data))
		if e != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 24000000 {
			return f, nil, badMedia
		}
		f.MIME = "image/" + kind
		switch kind {
		case "jpeg", "png":
			// Go decodes only the APNG cover. Reject animation control chunks.
			if kind == "png" {
				for b := data[8:]; len(b) >= 12; {
					size := uint64(binary.BigEndian.Uint32(b)) + 12
					if size > uint64(len(b)) || string(b[4:8]) == "acTL" {
						return f, nil, badMedia
					}
					b = b[size:]
				}
			}
			im, _, e := image.Decode(bytes.NewReader(data))
			if e != nil {
				return f, nil, badMedia
			}
			v := fingerprint(im)
			if cfg.Width > 1024 || cfg.Height > 1024 {
				small := image.NewNRGBA(image.Rect(0, 0, 448, 448))
				for y := 0; y < 448; y++ {
					for x := 0; x < 448; x++ {
						small.Set(x, y, im.At(x*cfg.Width/448, y*cfg.Height/448))
					}
				}
				im = small
			}
			if r, e := c.Predict(im); e == nil && r.Model == f.Model && r.Risk != nil {
				f.Result = r
			}
			return f, v, nil
		case "gif":
			format = "gif"
		default:
			return f, nil, badMedia
		}
	}
	timeout := 8 * time.Second
	limit := 32
	filter := "scale=224:224"
	if interval > 0 {
		timeout = 40 * time.Second
		limit = 180
		filter = "select='isnan(prev_selected_t)+gte(t-prev_selected_t," + strconv.Itoa(interval) + ")'," + filter
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	const size = 224 * 224 * 4
	bin := "ffmpeg"
	if runtime.GOOS == "darwin" {
		if _, err := exec.LookPath(bin); err != nil {
			bin = "/opt/homebrew/bin/ffmpeg"
		}
	}
	input := []string{"-protocol_whitelist", "pipe", "-f", format, "-i", "pipe:0"}
	var file *os.File
	// End-indexed MP4s need seeking. Only pass an unlinked private file
	// descriptor to FFmpeg, never enable arbitrary file or network URLs.
	if format == "mov" && needsSeek(data) {
		var err error
		file, err = os.CreateTemp("", "fizz-clip-*")
		if err != nil {
			return f, nil, errors.New("private video scratch space unavailable")
		}
		defer file.Close()
		if os.Remove(file.Name()) != nil {
			return f, nil, errors.New("cannot unlink video scratch file")
		}
		if _, err = file.Write(data); err != nil {
			return f, nil, errors.New("cannot buffer video")
		}
		if _, err = file.Seek(0, 0); err != nil {
			return f, nil, badMedia
		}
		input = []string{"-protocol_whitelist", "fd", "-f", "mov", "-fd", "0", "-i", "fd:"}
	}
	args := []string{"-nostdin", "-v", "error", "-xerror", "-max_alloc", "67108864", "-threads", "1"}
	if interval > 2 {
		input = append([]string{"-skip_frame", "nokey"}, input...)
	}
	args = append(args, input...)
	args = append(args, "-map", "0:v:0", "-an", "-sn", "-dn", "-vf", filter, "-fps_mode", "passthrough", "-frames:v", strconv.Itoa(limit+1), "-threads", "1", "-pix_fmt", "rgba", "-f", "rawvideo", "pipe:1")
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = []string{"LC_ALL=C"}
	if file != nil {
		cmd.Stdin = file
	} else {
		cmd.Stdin = bytes.NewReader(data)
	}
	raw, e := cmd.Output()
	if errors.Is(e, exec.ErrNotFound) {
		return f, nil, errors.New("install ffmpeg to import animations and clips")
	}
	if e != nil || len(raw) == 0 || len(raw)%size != 0 {
		return f, nil, badMedia
	}
	im := &image.RGBA{Pix: raw[:size], Stride: 896, Rect: image.Rect(0, 0, 224, 224)}
	v := fingerprint(im)
	if len(raw) > limit*size {
		return f, v, nil
	}
	var best Result
	for len(raw) > 0 {
		im.Pix = raw[:size]
		raw = raw[size:]
		r, e := c.Predict(im)
		if e != nil || r.Model != f.Model || r.Risk == nil || ctx.Err() != nil {
			return f, v, nil
		}
		if best.Risk == nil || *r.Risk > *best.Risk {
			best = r
		}
	}
	f.Result = best
	return f, v, nil
}

func needsSeek(b []byte) bool {
	for len(b) >= 8 {
		size := uint64(binary.BigEndian.Uint32(b))
		switch string(b[4:8]) {
		case "moov":
			return false
		case "mdat":
			return true
		}
		if size == 1 && len(b) >= 16 {
			size = binary.BigEndian.Uint64(b[8:])
		}
		if size < 8 || size > uint64(len(b)) {
			return false
		}
		b = b[size:]
	}
	return false
}
