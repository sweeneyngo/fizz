package providers

import (
	"errors"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"image"
	"testing"
)

type broken struct{ Mock }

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

func TestFrameOrdering(t *testing.T) {
	safe := Result{Label: Safe, Model: "v", Confidence: .99}
	uncertain := Result{Label: Review, Model: "v", Confidence: .8}
	high := Result{Label: Sensitive, Model: "v", Confidence: .96}
	for _, tc := range []struct{ a, b, want Result }{
		{safe, uncertain, uncertain}, {uncertain, safe, uncertain},
		{safe, high, high}, {high, safe, high}, {uncertain, high, high}, {high, uncertain, high},
	} {
		if combine(tc.a, tc.b) != tc.want {
			t.Fatal(tc)
		}
	}
}
