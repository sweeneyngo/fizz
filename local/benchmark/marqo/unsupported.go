//go:build !darwin || !arm64 || !cgo

package classifier

func Open(string) (Model, error) { return nil, ErrUnavailable }
