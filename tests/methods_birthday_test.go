// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

package tests

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/Warp-net/libp2p-nat-predict"
	"github.com/Warp-net/libp2p-nat-predict/methods"
)

func TestBirthdayProbability(t *testing.T) {
	// 512 ports a side out of 65535: 1 − e^(−512²/65535) ≈ 98%
	if p := methods.BirthdayProbability(512, 512, 65535); math.Abs(p-0.982) > 0.002 {
		t.Fatalf("P = %.4f", p)
	}
	if k := methods.PortsFor(0.98, 65535); k < 500 || k > 520 {
		t.Fatalf("K = %d for 98%%", k)
	}
	// Tailscale: 256 sockets against 1024 probes: 98%, about 10 s at 100/s
	if p := methods.BirthdayProbability(methods.TailscaleSockets, 1024, 65536); math.Abs(p-0.98) > 0.005 {
		t.Fatalf("Tailscale P = %.4f", p)
	}
	if d := methods.SprayDuration(1024, methods.TailscaleRate); d.Seconds() < 10 || d.Seconds() > 10.5 {
		t.Fatalf("duration %s", d)
	}
	if methods.BirthdayProbability(0, 10, 100) != 0 || methods.PortsFor(1, 100) != 100 {
		t.Fatal("edge cases")
	}
}

func TestSprayIsDistinctAndSkips(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	rng := natpredict.PortRange{Lo: 1000, Hi: 1099}
	ports := methods.Spray(60, rng, func(p int) bool { return p%2 == 0 }, r)
	seen := map[int]bool{}
	for _, p := range ports {
		if seen[p] || p%2 == 0 || !rng.Contains(p) {
			t.Fatalf("port %d", p)
		}
		seen[p] = true
	}
	if len(ports) != 50 {
		t.Fatalf("%d ports, want the 50 odd ones", len(ports))
	}
}
