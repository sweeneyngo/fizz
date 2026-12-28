// Package providers contains local synthetic fixtures only. No network access.
package providers

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"io"
	"time"
)

type Classifier interface {
	Version() string
	Predict(image.Image) (Result, error)
}
type Mock struct{}

const Version = "fixture-v1/t1"

func (Mock) Version() string { return Version }
func (Mock) Predict(im image.Image) (Result, error) {
	r, g, b, _ := im.At(0, 0).RGBA()
	l := Review
	if r > g && r > b {
		l = Sensitive
	} else if g > r && g > b {
		l = Safe
	}
	return Result{Label: l, Confidence: map[Label]float64{Safe: .98, Sensitive: .96, Review: .5}[l], Model: Version}, nil
}

// Only accept small generated PNG and GIF fixtures. Reject other codecs and
// incomplete animation streams before classifying any frame.
func Classify(c Classifier, data []byte) (out Result) {
	unknown := Result{Label: Review}
	if c == nil {
		return unknown
	}
	unknown.Model = c.Version()
	if len(data) > 1<<20 {
		return unknown
	}
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 256 || cfg.Height > 256 {
		return unknown
	}
	var frames []image.Image
	switch kind {
	case "png":
		im, e := png.Decode(bytes.NewReader(data))
		if e != nil {
			return unknown
		}
		frames = []image.Image{im}
	case "gif":
		if !boundedGIF(data) {
			return unknown
		}
		g, e := gif.DecodeAll(bytes.NewReader(data))
		if e != nil {
			return unknown
		}
		for _, im := range g.Image {
			if im.Bounds() != image.Rect(0, 0, cfg.Width, cfg.Height) {
				return unknown
			}
			frames = append(frames, im)
		}
	default:
		return unknown
	}
	deadline := time.Now().Add(time.Second)
	for _, im := range frames {
		r, e := c.Predict(im)
		if e != nil || time.Now().After(deadline) || r.Model != unknown.Model {
			return unknown
		}
		out = combine(out, r)
	}
	if out.Model == "" {
		return unknown
	}
	return out
}

// Count image descriptors before DecodeAll allocates the frame buffers.
func boundedGIF(data []byte) bool {
	if len(data) < 13 {
		return false
	}
	table := func(flags byte) int {
		if flags&128 == 0 {
			return 0
		}
		return 6 << (flags & 7)
	}
	r := bytes.NewReader(data[13:])
	skip := func(n int) bool { _, err := io.CopyN(io.Discard, r, int64(n)); return err == nil }
	if !skip(table(data[10])) {
		return false
	}
	count := 0
	for {
		b, e := r.ReadByte()
		if e != nil {
			return false
		}
		switch b {
		case 0x3b:
			return count > 0 && r.Len() == 0
		case 0x21:
			if !skip(1) {
				return false
			}
		case 0x2c:
			count++
			var desc [9]byte
			if count > 12 || !skipRead(r, desc[:]) || !skip(table(desc[8])+1) {
				return false
			}
		default:
			return false
		}
		for {
			size, e := r.ReadByte()
			if e != nil || !skip(int(size)) {
				return false
			}
			if size == 0 {
				break
			}
		}
	}
}
func skipRead(r io.Reader, b []byte) bool { _, e := io.ReadFull(r, b); return e == nil }

func Fixture(name string) []byte {
	palette := color.Palette{color.RGBA{0, 220, 0, 255}, color.RGBA{220, 0, 0, 255}, color.Gray{120}}
	frame := func(i byte) *image.Paletted {
		im := image.NewPaletted(image.Rect(0, 0, 8, 8), palette)
		for k := range im.Pix {
			im.Pix[k] = i
		}
		return im
	}
	var buf bytes.Buffer
	switch name {
	case "landscape", "sunrise":
		return landscape(name == "sunrise")
	case "green":
		png.Encode(&buf, frame(0))
	case "gray":
		png.Encode(&buf, frame(2))
	case "animation":
		gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{frame(0), frame(1)}, Delay: []int{5, 5}})
	}
	return buf.Bytes()
}
func Sum(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

type Post struct {
	ID         string
	Media      []string
	Restricted bool
}
type Source interface {
	Page(source, cursor string) ([]Post, string, error)
	Lookup(id string) (Post, bool)
	Remove(source, id string) error
}
type Feed struct {
	Local       bool
	Removed     map[string]bool
	Changes     map[string]string
	FailCleanup bool
}

func (f *Feed) Lookup(id string) (Post, bool) {
	p := Post{ID: id}
	switch id {
	case "101", "102":
		p.Media = []string{"green"}
	case "103":
		p.Media = []string{"green", "animation"}
	case "104":
		p.Media = []string{"gray"}
	case "105":
	case "107":
		if !f.Local {
			return p, false
		}
		p.Media = []string{"landscape", "sunrise"}
	case "106":
		p.Restricted = true
	default:
		return p, false
	}
	switch f.Changes[id] {
	case "deleted":
		return p, false
	case "private":
		p.Restricted = true
	case "edited":
		p.Media = []string{"gray", "green"}
	}
	return p, true
}
func (f *Feed) Page(source, cursor string) ([]Post, string, error) {
	ids := []string{"101", "102", "104", "106"}
	if source == "bookmarks" {
		ids = []string{"101", "103", "105"}
		if f.Local {
			ids = append(ids, "107")
		}
	}
	next := "2"
	if cursor == "2" {
		ids = ids[2:]
		next = ""
	} else {
		ids = ids[:2]
	}
	var page []Post
	for _, id := range ids {
		if p, ok := f.Lookup(id); ok && !p.Restricted && !f.Removed[source+id] {
			page = append(page, p)
		}
	}
	return page, next, nil
}
func (f *Feed) Remove(source, id string) error {
	if f.FailCleanup {
		f.FailCleanup = false
		return fmt.Errorf("cleanup failed")
	}
	if f.Removed == nil {
		f.Removed = map[string]bool{}
	}
	f.Removed[source+id] = true
	return nil
}

// Keep the riskiest sampled frame. A decode or prediction error is handled
// separately and sends the entire attachment to review.
func combine(a, b Result) Result {
	if a.Model == "" {
		return b
	}
	if a.Label == Sensitive || b.Label == Sensitive {
		if a.Label != Sensitive || b.Label == Sensitive && b.Confidence > a.Confidence {
			return b
		}
		return a
	}
	if a.Label == Review {
		return a
	}
	if b.Label == Review || b.Confidence < a.Confidence {
		return b
	}
	return a
}
