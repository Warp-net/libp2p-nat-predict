// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

package tests

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/Warp-net/libp2p-nat-predict"
	"github.com/Warp-net/libp2p-nat-predict/methods"
)

func TestPoissonDensity(t *testing.T) {
	m := methods.NewPoisson(rng, 2)
	for i, p := range []int{50000, 50002, 50006} {
		m.Update(Obs(i, Dest(i), p))
	}
	var sum float64
	for p := rng.Lo; p <= rng.Hi; p++ {
		sum += m.Density(Obs(3, Dest(3), p))
	}
	if math.Abs(sum-1) > 1e-6 {
		t.Fatalf("density sums to %.8f", sum)
	}
}

func TestPoissonLearnsRate(t *testing.T) {
	m := methods.NewPoisson(rng, 1)
	port := 30000
	for i := range 20 {
		m.Update(Obs(i, Dest(i), port))
		port += 1 + 4 // four foreign allocations every 200 ms: 20 per second
	}
	found := false
	for _, c := range m.Candidates(Obs(20, "", 0), 3) {
		found = found || c.Port == port
	}
	if !found {
		t.Fatalf("port %d is not among the top 3", port)
	}
}

func TestHuangMethods(t *testing.T) {
	obs := make([]natpredict.Observation, 0, 11)
	port := 30000
	for i := range 11 {
		obs = append(obs, Obs(i, Dest(i), port))
		port += 1 + 3 // three foreign allocations every 200 ms
	}
	if l := methods.PoissonRate(obs, rng, 1); math.Abs(l-15) > 1e-9 {
		t.Fatalf("λ %.3f/s, want 15", l)
	}
	evm := methods.EVM(30000, 15, 100*time.Millisecond, 200*time.Millisecond, 3, rng)
	// s + s·λ·(T + ts) = s·(1 + 15·0.3) = 5.5 s
	if !slices.Equal(evm, []int{30006, 30011, 30017}) {
		t.Fatalf("EVM %v", evm)
	}
	r := rand.New(rand.NewPCG(7, 7))
	var mean float64
	const draws = 20000
	for range draws {
		mean += float64(methods.PoissonSample(15, 100*time.Millisecond, r))
	}
	if mean /= draws; math.Abs(mean-1.5) > 0.05 {
		t.Fatalf("Poisson sampling mean %.3f, want 1.5", mean)
	}
	psm := methods.PSM(30000, 15, 100*time.Millisecond, 0, 4, r, rng)
	for i := 1; i < len(psm); i++ {
		if psm[i] <= psm[i-1] {
			t.Fatalf("PSM must move forward: %v", psm)
		}
	}
}
