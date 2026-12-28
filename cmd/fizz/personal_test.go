package main

import "testing"

func TestPersonalConnect(t *testing.T) {
	c, _, err := parse([]string{"personal", "connect", "https://example.invalid", "--confirm"})
	if err != nil || c.Source != "https://example.invalid" || !c.Confirm || c.Value != "connect" {
		t.Fatal("lost origin or consent", err, c.Source, c.Confirm)
	}
}
