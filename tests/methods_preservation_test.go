// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

package tests

import (
	"math/rand/v2"
	"testing"

	"github.com/Warp-net/libp2p-nat-predict"
	"github.com/Warp-net/libp2p-nat-predict/methods"
)

func TestPreservationProbe(t *testing.T) {
	keep := &FakeNAT{Allocate: func(local int) int { return local }}
	r, err := methods.ProbePreservation(t.Context(), keep.Opener(), 4001, Dest(0))
	if err != nil || !r.Preserved || r.Observation.ExtPort != 4001 {
		t.Fatalf("%+v %v", r, err)
	}
	shift := &FakeNAT{Allocate: func(local int) int { return local + 7 }}
	r, err = methods.ProbePreservation(t.Context(), shift.Opener(), 4001, Dest(0))
	if err != nil || r.Preserved {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestPreservationRandomPort(t *testing.T) {
	keep := &FakeNAT{Allocate: func(local int) int { return local }}
	s, err := methods.RandomPort(t.Context(), keep.Opener(), rand.New(rand.NewPCG(3, 3)), natpredict.DefaultRange, 3)
	if err != nil || !natpredict.DefaultRange.Contains(s.LocalPort()) {
		t.Fatalf("socket %v err %v", s, err)
	}
	ok, o, err := methods.QualifyPreservation(t.Context(), s, Dest(1))
	if err != nil || !ok || o.ExtPort != s.LocalPort() {
		t.Fatalf("qualify %v %+v %v", ok, o, err)
	}
}
