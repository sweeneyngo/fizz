//go:build darwin && arm64 && cgo

package classifier

import (
	"image"
	"path/filepath"
	"sync"

	"github.com/sweeneyngo/fizz/internal/domain"
	ort "github.com/yalue/onnxruntime_go"
)

type engine struct {
	mu      sync.Mutex
	in, out *ort.Tensor[float32]
	session *ort.AdvancedSession
}

func (e *engine) Version() string { return Version }
func (e *engine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session != nil {
		e.session.Destroy()
		e.session = nil
	}
	if e.in != nil {
		e.in.Destroy()
		e.in = nil
	}
	if e.out != nil {
		e.out.Destroy()
		e.out = nil
	}
	ort.DestroyEnvironment()
}

// Open owns a single process-wide CPU session for the serialized Fizz worker.
func Open(dir string) (Model, error) {
	lib := filepath.Join(dir, "libonnxruntime.dylib")
	if _, err := verified(lib, runtimeHash); err != nil {
		return nil, err
	}
	b, err := verified(filepath.Join(dir, "marqo.onnx"), modelHash)
	if err != nil {
		return nil, err
	}
	ort.SetSharedLibraryPath(lib)
	if err = ort.InitializeEnvironment(); err != nil {
		return nil, err
	}
	e := &engine{}
	ok := false
	defer func() {
		if !ok {
			e.Close()
		}
	}()
	opts, err := ort.NewSessionOptions()
	if err != nil {
		return nil, err
	}
	defer opts.Destroy()
	if err = opts.SetIntraOpNumThreads(2); err != nil {
		return nil, err
	}
	if err = opts.SetInterOpNumThreads(1); err != nil {
		return nil, err
	}
	e.in, err = ort.NewEmptyTensor[float32](ort.NewShape(1, 3, side, side))
	if err != nil {
		return nil, err
	}
	e.out, err = ort.NewEmptyTensor[float32](ort.NewShape(1, 2))
	if err != nil {
		return nil, err
	}
	e.session, err = ort.NewAdvancedSessionWithONNXData(b, []string{"pixel_values"}, []string{"logits"}, []ort.Value{e.in}, []ort.Value{e.out}, opts)
	if err != nil {
		return nil, err
	}
	ok = true
	return e, nil
}
func (e *engine) Predict(im image.Image) (domain.Result, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session == nil || prepare(im, e.in.GetData()) != nil || e.session.Run() != nil {
		return domain.Result{Label: domain.Review, Model: Version}, ErrUnavailable
	}
	values := e.out.GetData()
	return decision(values[0], values[1])
}
