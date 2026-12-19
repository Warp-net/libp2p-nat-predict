// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

package tests

import (
	"math"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/Warp-net/libp2p-nat-predict/methods"
)

func TestKellerTrafficRate(t *testing.T) {
	// 100 samples 8 ms apart, two foreign allocations between each pair,
	// one jump that must not count as traffic
	ports := []int{20000}
	for i := 1; i < methods.KellerRateSamples; i++ {
		d := 3
		if i == 50 {
			d = 5000
		}
		ports = append(ports, ports[i-1]+d)
	}
	span := time.Duration(methods.KellerRateSamples-1) * methods.KellerRateSpacing
	want := float64(2*(methods.KellerRateSamples-2)) / span.Seconds()
	if got := methods.TrafficRate(ports, span, 100); math.Abs(got-want) > 1e-9 {
		t.Fatalf("rate %.2f, want %.2f", got, want)
	}
}

func TestKellerDEVM(t *testing.T) {
	// λ = 20/s, t_p = 300 ms, Δt = 10 ms: round(6) + 30 + 30·0.2 = 42
	if p := methods.DEVM(30000, 20, 300*time.Millisecond, methods.KellerInterval, rng); p != 30042 {
		t.Fatalf("DEVM %d", p)
	}
	r := rand.New(rand.NewPCG(1, 1))
	var mean float64
	for range 2000 {
		mean += float64(methods.DPSM(30000, 20, 300*time.Millisecond, methods.KellerInterval, r, rng) - 30000)
	}
	if mean /= 2000; math.Abs(mean-42) > 1 {
		t.Fatalf("DPSM mean offset %.1f, want about 42", mean)
	}
}

func TestKellerRandomHeuristics(t *testing.T) {
	r := rand.New(rand.NewPCG(2, 2))
	monitored := []int{40000, 31000, 52000}
	for range 100 {
		p := methods.RandomTarget(monitored, r, rng)
		ok := false
		for _, m := range monitored {
			ok = ok || p == m+1 || p == m+2
		}
		if !ok {
			t.Fatalf("target %d is no monitored port +1 or +2", p)
		}
		if s := methods.SmallestTarget(monitored, r, rng); s != 31001 && s != 31002 {
			t.Fatalf("smallest target %d", s)
		}
	}
}
