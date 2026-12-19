// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

package tests

import (
	"math"
	"testing"

	"github.com/Warp-net/libp2p-nat-predict"
	"github.com/Warp-net/libp2p-nat-predict/methods"
)

// blockOf is the range the candidates after one mapping at port span.
func blockOf(size, port int) natpredict.PortRange {
	m := methods.NewPortBlock(rng, size)
	m.Update(Obs(0, Dest(0), port))
	cands := m.Candidates(Obs(1, "", 0), 1<<16)
	b := natpredict.PortRange{Lo: port, Hi: port}
	for _, c := range cands {
		b.Lo, b.Hi = min(b.Lo, c.Port), max(b.Hi, c.Port)
	}
	return b
}

func TestPortBlockLayout(t *testing.T) {
	// blocks of 249 laid out from 1024: 1024–1272, 1273–1521, ..., the last
	// one cut at 65535
	if b := blockOf(249, 1024); b != (natpredict.PortRange{Lo: 1024, Hi: 1272}) {
		t.Fatalf("first block %+v", b)
	}
	if b := blockOf(249, 1300); b != (natpredict.PortRange{Lo: 1273, Hi: 1521}) {
		t.Fatalf("second block %+v", b)
	}
	if b := blockOf(249, 65535); b != (natpredict.PortRange{Lo: 65515, Hi: 65535}) {
		t.Fatalf("last block %+v", b)
	}
}

func TestPortBlockDensity(t *testing.T) {
	m := methods.NewPortBlock(rng, 256)
	for i, p := range []int{5200, 5210, 5130} {
		m.Update(Obs(i, Dest(i), p))
	}
	var sum float64
	for p := rng.Lo; p <= rng.Hi; p++ {
		sum += m.Density(Obs(3, Dest(3), p))
	}
	if math.Abs(sum-1) > 1e-6 {
		t.Fatalf("density sums to %.8f", sum)
	}
	cands := m.Candidates(Obs(3, "", 0), 300)
	b := natpredict.PortRange{Lo: 5120, Hi: 5375} // the block of 256 that holds 5200
	if len(cands) != b.Size()-3 || cands[0].Port != 5131 {
		t.Fatalf("%d candidates, first %d", len(cands), cands[0].Port)
	}
	for _, c := range cands {
		if !b.Contains(c.Port) || c.Port == 5200 || c.Port == 5210 || c.Port == 5130 {
			t.Fatalf("candidate %d", c.Port)
		}
	}
}
