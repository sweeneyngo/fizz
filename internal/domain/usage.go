package domain

import "time"

// A reservation counts toward Fizz's local limit even when the read fails.
type XUsageLine struct {
	Feature             string
	Reservations, Cents int
}
type XCharge struct {
	Micros        int64
	Recorded      time.Time
	EstimateCents int
}
type XUsage struct {
	Month          string
	Months         []string
	ReservedCents  int
	Features, Days []XUsageLine
	Charge         *XCharge
}
