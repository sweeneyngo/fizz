package main

import "testing"

func TestUsageFlags(t *testing.T) {
	c, j, err := parse([]string{"x", "usage", "--month", "2026-12", "--actual-usd", "1.001", "--confirm", "--json"})
	if err != nil || !j || c.Month != "2026-12" || c.ActualUSD != "1.001" || !c.Confirm || c.Value != "usage" {
		t.Fatal(err)
	}
}
