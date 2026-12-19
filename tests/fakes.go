// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package tests holds every test, simulation and lab of natpredict. They use
// the public API only.
package tests

import (
	"context"
	"fmt"
	"time"

	"github.com/Warp-net/libp2p-nat-predict"
)

var Base = time.Unix(1_700_000_000, 0)

// Obs is the i-th mapping, 200 ms apart, from local port 40000.
func Obs(i int, dest string, port int) natpredict.Observation {
	return natpredict.Observation{
		Time: Base.Add(time.Duration(i) * 200 * time.Millisecond), LocalPort: 40000, Dest: dest, ExtPort: port,
	}
}

// Dest is the i-th distinct destination.
func Dest(i int) string {
	return fmt.Sprintf("198.51.100.%d:6881", 1+i%250)
}

// FakeNAT maps every new flow with Allocate.
type FakeNAT struct {
	Allocate func(local int) int
	Flows    int
}

// Opener opens sockets on the fake NAT; local port 0 picks 50000.
func (n *FakeNAT) Opener() natpredict.Opener {
	return func(_ context.Context, local int) (natpredict.Socket, error) {
		if local == 0 {
			local = 50000
		}
		return &socket{nat: n, local: local}, nil
	}
}

type socket struct {
	nat   *FakeNAT
	local int
}

func (s *socket) LocalPort() int { return s.local }
func (s *socket) Close() error   { return nil }

func (s *socket) Probe(_ context.Context, dst string) (natpredict.Observation, error) {
	s.nat.Flows++
	return natpredict.Observation{Time: Base, LocalPort: s.local, Dest: dst, ExtPort: s.nat.Allocate(s.local)}, nil
}

// rng is the port range every test allocates from.
var rng = natpredict.DefaultRange
