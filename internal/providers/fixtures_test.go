package providers

import (
	"errors"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"image"
	"testing"
)

type broken struct{}

func (broken) Predict(image.Image) (Result, error) {
	return Result{Label: Safe}, errors.New("missing model")
}
func TestClassify(t *testing.T) {
	for name, want := range map[string]Label{"green": Safe, "gray": Review, "animation": Sensitive, "bad": Review} {
		if got := Classify(Mock{}, Fixture(name)); got.Label != want {
			t.Errorf("%s got %s", name, got.Label)
		}
	}
	b := Fixture("animation")
	for n := range b {
		if Classify(Mock{}, b[:n]).Label != Review {
			t.Fatalf("truncated GIF %d", n)
		}
	}
	if Classify(broken{}, Fixture("green")).Label != Review {
		t.Fatal("model failure")
	}
}
func BenchmarkFixture(b *testing.B) {
	for _, name := range []string{"green", "gray", "animation"} {
		b.Run(name, func(b *testing.B) {
			data := Fixture(name)
			b.ReportAllocs()
			for b.Loop() {
				Classify(Mock{}, data)
			}
		})
	}
}
