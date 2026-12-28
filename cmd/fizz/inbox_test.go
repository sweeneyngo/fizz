package main

import (
	. "github.com/sweeneyngo/fizz/internal/domain"
	"io"
	"strings"
	"testing"
)

func TestInboxConsent(t *testing.T) {
	for _, test := range []struct {
		input string
		want  int
	}{{"nsfw\n", 0}, {"sfw\nno\nq\n", 0}, {"import\nyes\nq\n", 0}, {"nsfw\nyes\nq\n", 1}} {
		actions := 0
		run := func(c Command) (Response, error) {
			if c.Value != "inbox" {
				actions++
				if c.Value != "resolve" || !c.Confirm || c.Label != Sensitive || c.ID != "one" {
					t.Fatal(c)
				}
			}
			return Response{History: &HistoryReport{Rows: []HistoryRow{{ID: "one", State: "review"}}}}, nil
		}
		if err := inbox(strings.NewReader(test.input), io.Discard, Command{Op: "x", Value: "inbox"}, run, nil); err != nil || actions != test.want {
			t.Fatal(test, err)
		}
	}
}
