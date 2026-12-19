// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

package tests

import (
	"slices"
	"testing"

	"github.com/Warp-net/libp2p-nat-predict"
	"github.com/Warp-net/libp2p-nat-predict/methods"
)

func feedJump(m natpredict.Method, ports ...int) {
	for i, p := range ports {
		m.Update(Obs(i, Dest(i), p))
	}
}

func TestJumpFirstOrder(t *testing.T) {
	m := methods.NewJump(natpredict.DefaultRange)
	feedJump(m, 2000, 2001, 2002)
	if c := m.Candidates(Obs(3, "", 0), 1); len(c) != 1 || c[0].Port != 2003 {
		t.Fatalf("candidates %+v", c)
	}
}

func TestJumpSecondOrder(t *testing.T) {
	// differences +12, −4 repeat: two parallel lines of slope 4
	m := methods.NewJump(natpredict.DefaultRange)
	feedJump(m, 2000, 2012, 2008, 2020)
	var ports []int
	for _, c := range m.Candidates(Obs(4, "", 0), 3) {
		ports = append(ports, c.Port)
	}
	if !slices.Equal(ports, []int{2016, 2028, 2024}) {
		t.Fatalf("candidates %v", ports)
	}
	if m.Density(Obs(4, "", 2016)) != 1-0.3 || m.Density(Obs(4, "", 2017)) != 0 {
		t.Fatal("density")
	}
}

func TestJumpNeedsTwoNPorts(t *testing.T) {
	m := methods.NewJump(natpredict.DefaultRange)
	feedJump(m, 2000, 2012, 2008)
	if c := m.Candidates(Obs(3, "", 0), 1); c != nil {
		t.Fatalf("a fit from three ports of a second-order NAT: %+v", c)
	}
	feedJump(m, 5000, 61000, 33333, 1999, 45678)
	if c := m.Candidates(Obs(8, "", 0), 1); c != nil {
		t.Fatalf("a fit on random ports: %+v", c)
	}
}
