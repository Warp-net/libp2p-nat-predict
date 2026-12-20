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
	if d := m.Density(Obs(4, "", 2016)); d < 0.5 || m.Density(Obs(4, "", 2017)) != 0 {
		t.Fatalf("density %g of the next port, %g off the lattice", d, m.Density(Obs(4, "", 2017)))
	}
}

// jumpPort is the n-th port of a third-order jump function: three ports in a
// row, then four skipped.
func jumpPort(n int) int {
	return 30000 + 7*(n/3) + n%3
}

func TestJumpSkipsForeignAllocations(t *testing.T) {
	// other hosts took the ports in between: no difference repeats
	m := methods.NewJump(natpredict.DefaultRange)
	ns := []int{0, 2, 4, 5, 9, 10, 13, 17, 19, 20, 24, 27, 28, 30, 33, 35}
	for i, n := range ns {
		m.Update(Obs(i, Dest(i), jumpPort(n)))
	}
	q := Obs(len(ns), "", 0)
	on, off := q, q
	on.ExtPort, off.ExtPort = jumpPort(37), jumpPort(35)+3
	if m.Density(on) < 3*m.Density(off) {
		t.Fatalf("density %g on the lattice, %g off it", m.Density(on), m.Density(off))
	}
	var ports []int
	for _, c := range m.Candidates(q, 8) {
		ports = append(ports, c.Port)
	}
	for n := 36; n <= 39; n++ {
		if !slices.Contains(ports, jumpPort(n)) {
			t.Fatalf("port %d missing from %v", jumpPort(n), ports)
		}
	}
	if m.Class() != natpredict.ClassSequential {
		t.Fatalf("class %s", m.Class())
	}
}

func TestJumpKeepsLatticeAcrossBreak(t *testing.T) {
	m := methods.NewJump(natpredict.DefaultRange)
	for i, n := range []int{0, 2, 4, 5, 9, 10, 13, 17} {
		m.Update(Obs(i, Dest(i), jumpPort(n)))
	}
	later := methods.JumpBreak + time.Minute
	for i, n := range []int{900, 902, 903, 905, 909, 910, 913, 917} {
		o := Obs(i, Dest(8+i), jumpPort(n))
		o.Time = o.Time.Add(later)
		m.Update(o)
	}
	q := Obs(8, "", 0)
	q.Time = q.Time.Add(later)
	on, off := q, q
	on.ExtPort, off.ExtPort = jumpPort(919), jumpPort(917)+3
	if m.Density(on) < 3*m.Density(off) {
		t.Fatalf("density %g on the lattice, %g off it", m.Density(on), m.Density(off))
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
