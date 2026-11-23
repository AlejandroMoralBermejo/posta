package bootid

import (
	"testing"
	"time"
)

func TestCurrentIsStableWithinABoot(t *testing.T) {
	a, err := Current()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Current()
	if a == "" || a != b {
		t.Fatalf("Current() = %q y luego %q", a, b)
	}
}

func TestBootTimeRoundingAbsorbsJitter(t *testing.T) {
	boot := time.Date(2026, 11, 23, 8, 19, 27, 0, time.UTC)
	if fromBootTime("x-", boot) != fromBootTime("x-", boot.Add(20*time.Second)) {
		t.Fatal("dos cálculos del mismo arranque con segundos de diferencia deben dar el mismo id")
	}
	if fromBootTime("x-", boot) == fromBootTime("x-", boot.Add(2*time.Hour)) {
		t.Fatal("arranques distintos deben dar ids distintos")
	}
}
