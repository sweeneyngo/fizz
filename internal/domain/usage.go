package domain

import "time"

// A reservation counts toward Fizz's local limit even when the read fails.
type XUsageLine struct {
	Feature             string
	Reservations, Cents int
}
type XCharge struct {
	Micros   int64
	Recorded time.Time
	// Resource estimate when the total was entered. Nil without tracked reads
	// or for older entries, which stored only local reservations.
	EstimatedMicros *int64
}
type XResourceLine struct {
	Resource string
	Count    int
	Micros   int64
}
type XUsage struct {
	TrackedFrom     time.Time
	EstimatedMicros int64
	Resources       []XResourceLine
	Month           string
	Months          []string
	ReservedCents   int
	Features, Days  []XUsageLine
	Charge          *XCharge
}
