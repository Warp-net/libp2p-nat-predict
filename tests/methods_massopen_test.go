// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

package tests

import (
	"slices"
	"testing"
	"time"

	"github.com/Warp-net/libp2p-nat-predict"
	"github.com/Warp-net/libp2p-nat-predict/methods"
)

func TestWavesWiden(t *testing.T) {
	cands := make([]natpredict.Candidate, 100)
	for i := range cands {
		cands[i] = natpredict.Candidate{Port: 20000 + i, Score: 0.01}
	}
	s := methods.NewWaves(32).Plan(cands, "peer", time.Unix(0, 0))
	var sizes []int
	for a := range 5 {
		sizes = append(sizes, len(s.Wave(a).Candidates))
	}
	if !slices.Equal(sizes, []int{4, 8, 32, 32, 32}) {
		t.Fatalf("sizes %v", sizes)
	}
	if methods.NewWaves(0).Max() != 8 || methods.NewWaves(64).Max() != 64 {
		t.Fatal("max")
	}
}

func TestMassOpen(t *testing.T) {
	next := 30000
	nat := &FakeNAT{Allocate: func(int) int { next++; return next }}
	sockets, obs, err := methods.MassOpen(t.Context(), nat.Opener(), methods.KellerProgressingOpen, Dest(0))
	if err != nil || len(sockets) != methods.KellerProgressingOpen || len(obs) != methods.KellerProgressingOpen {
		t.Fatalf("%d sockets, %d observations, %v", len(sockets), len(obs), err)
	}
	if obs[0].ExtPort != 30001 || obs[methods.KellerProgressingOpen-1].ExtPort != 30000+methods.KellerProgressingOpen {
		t.Fatalf("ports %d..%d", obs[0].ExtPort, obs[methods.KellerProgressingOpen-1].ExtPort)
	}
}
