// Package classifier sends bounded RGB frames over private pipes to a single
// CPU-only worker. It has no HTTP listener or access to Fizz credentials.
package classifier

import (
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/sweeneyngo/fizz/internal/domain"
)

const Version = "owenelliott/image-safety-classifier-s/t1"

var unavailable = errors.New("local classifier unavailable")

type Worker struct {
	mu     sync.Mutex
	cmd    *exec.Cmd
	input  io.WriteCloser
	output io.ReadCloser
}

func (w *Worker) Version() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cmd == nil {
		return Version + "/unavailable"
	}
	return Version
}

func Open(dir string) (*Worker, error) {
	w := new(Worker)
	// Node resolves its entry point before enforcing the read allowlist.
	// Use the same path on both sides, including macOS /var -> /private/var.
	dir, e := filepath.EvalSymlinks(dir)
	if e != nil || !filepath.IsAbs(dir) {
		return w, unavailable
	}
	node, e := os.ReadFile(filepath.Join(dir, "node.path"))
	if e != nil || !filepath.IsAbs(string(node)) {
		return w, unavailable
	}
	cmd := exec.Command(string(node), "--permission", "--allow-fs-read="+dir, filepath.Join(dir, "worker.cjs"))
	cmd.Env = []string{"LC_ALL=C"}
	cmd.Dir = dir
	w.input, e = cmd.StdinPipe()
	if e != nil {
		return w, unavailable
	}
	w.output, e = cmd.StdoutPipe()
	if e != nil {
		w.input.Close()
		return w, unavailable
	}
	if e = cmd.Start(); e != nil {
		return w, unavailable
	}
	w.cmd = cmd
	timer := time.AfterFunc(5*time.Second, func() { cmd.Process.Kill() })
	var ready [6]byte
	_, e = io.ReadFull(w.output, ready[:])
	if !timer.Stop() || e != nil || string(ready[:]) != "READY\n" {
		w.Close()
		return w, unavailable
	}
	return w, nil
}
func (w *Worker) stop() {
	if w.cmd == nil {
		return
	}
	w.input.Close()
	w.cmd.Process.Kill()
	w.cmd.Wait()
	w.cmd = nil
}
func (w *Worker) Close() { w.mu.Lock(); defer w.mu.Unlock(); w.stop() }

// A score alone can never mark media SFW. Only the owner can.
func decision(p float64) (domain.Result, error) {
	r := domain.Result{Model: Version, Label: domain.Review}
	if math.IsNaN(p) || p < 0 || p > 1 {
		return r, unavailable
	}
	r.Risk = &p
	r.Confidence = math.Max(p, 1-p)
	if p >= 0.90 {
		r.Label = domain.Sensitive
	}
	return r, nil
}

func (w *Worker) Predict(src image.Image) (domain.Result, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	unknown := domain.Result{Model: Version, Label: domain.Review}
	if src == nil || w.cmd == nil {
		return unknown, unavailable
	}
	b := src.Bounds()
	if b.Empty() || b.Dx() > 2048 || b.Dy() > 2048 {
		return unknown, unavailable
	}
	canvas := image.NewRGBA(b)
	draw.Draw(canvas, b, image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(canvas, b, src, b.Min, draw.Over)
	data := make([]byte, 8+3*b.Dx()*b.Dy())
	binary.BigEndian.PutUint32(data, uint32(b.Dx()))
	binary.BigEndian.PutUint32(data[4:], uint32(b.Dy()))
	for i, j := 0, 8; i < len(canvas.Pix); i, j = i+4, j+3 {
		copy(data[j:j+3], canvas.Pix[i:i+3])
	}
	p := w.cmd.Process
	timer := time.AfterFunc(time.Second, func() { p.Kill() })
	_, e := w.input.Write(data)
	var score float64
	if e == nil {
		e = binary.Read(w.output, binary.BigEndian, &score)
	}
	if !timer.Stop() || e != nil {
		w.stop()
		return unknown, unavailable
	}
	return decision(score)
}
