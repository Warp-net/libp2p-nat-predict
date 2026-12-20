// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

package tests

import (
	"math"
	"testing"
	"time"

	"github.com/Warp-net/libp2p-nat-predict"
	"github.com/Warp-net/libp2p-nat-predict/methods"
)

func TestCounterRateAndCandidates(t *testing.T) {
	m := methods.NewCounter(natpredict.DefaultRange)
	port := 30000
	for i := range 10 {
		m.Update(Obs(i, Dest(i), port))
		port += 1 + 2 // two foreign allocations every 200 ms
	}
	// λ = 10/s: two foreign allocations expected in the next 200 ms
	c := m.Candidates(Obs(10, "", 0), 3)
	if c[0].Port != port-3+2 && c[0].Port != port {
		t.Fatalf("top candidate %d, want around %d", c[0].Port, port)
	}
	var sum float64
	for p := 29000; p <= 33000; p++ {
		sum += m.Density(Obs(10, "", p))
	}
	if math.Abs(sum-1) > 1e-6 {
		t.Fatalf("density sums to %.8f", sum)
	}
}

func TestCounterExpectedOffset(t *testing.T) {
	// λ = 5 per second, packets 10 ms apart after a 100 ms silence
	got := methods.ExpectedOffset(5, 10*time.Millisecond, 100*time.Millisecond, 3)
	if math.Abs(got-(0.5+3*1.05)) > 1e-9 {
		t.Fatalf("offset %.3f", got)
	}
	if b, g := methods.BabyStepGiantStep(4); b != 4 || g != 8 {
		t.Fatalf("steps %d %d", b, g)
	}
}

func TestPerDestination(t *testing.T) {
	m := methods.NewPerDestination(natpredict.DefaultRange)
	for i, p := range []int{5000, 9000, 5001, 9001} {
		m.Update(Obs(i, []string{"10.0.0.1:1", "10.0.0.2:1"}[i%2], p))
	}
	if c := m.Candidates(Obs(4, "10.0.0.1:2", 0), 1); c[0].Port != 5002 {
		t.Fatalf("candidates %+v", c)
	}
	if m.Candidates(Obs(4, "10.0.0.9:1", 0), 1) != nil {
		t.Fatal("a new host cannot be predicted")
	}
}
