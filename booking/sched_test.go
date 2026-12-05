package main

import (
	"testing"
	"time"
)

func TestParseScheduleMondayFirst(t *testing.T) {
	w, err := parseSchedule(defaultSchedule)
	if err != nil {
		t.Fatal(err)
	}
	if len(w[time.Monday]) != 2 || len(w[time.Friday]) != 1 || len(w[time.Sunday]) != 0 || len(w[time.Saturday]) != 0 {
		t.Fatalf("unexpected windows: %v", w)
	}
	if _, err := parseSchedule("0=07:00-09:00"); err == nil {
		t.Fatal("0 must be rejected")
	}
	if w, _ := parseSchedule("7=10:00-12:00"); len(w[time.Sunday]) != 1 {
		t.Fatal("7 must map to Sunday")
	}
}
