package main

import (
	"testing"
	"time"
)

func TestFollowInput(t *testing.T) {
	for _, tc := range []struct {
		path                   string
		interval               time.Duration
		follow, explicit, want bool
	}{
		{"experiment.JSONL", 0, false, false, true},
		{"snapshot.json", 0, false, false, false},
		{"", 0, false, false, false},
		{"demo.jsonl", time.Second, false, false, false},
		{"demo.jsonl", 0, false, true, false},
		{"experiment.jsonl", 0, true, true, true},
	} {
		if got := followInput(tc.path, tc.interval, tc.follow, tc.explicit); got != tc.want {
			t.Errorf("followInput(%+v) = %t, want %t", tc, got, tc.want)
		}
	}
}
