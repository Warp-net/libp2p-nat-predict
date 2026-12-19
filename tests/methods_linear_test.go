// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

package tests

import (
	"context"
	"errors"
	"net"
	"testing"

	"github.com/Warp-net/libp2p-nat-predict"
	"github.com/Warp-net/libp2p-nat-predict/methods"
)

// takedaNAT maps a flow by its destination: perAddress reuses the mapping for
// another port of the same address.
type takedaNAT struct {
	next, step int
	perAddress bool
	flows      map[string]int
}

func (n *takedaNAT) Probe(_ context.Context, dst string) (natpredict.Observation, error) {
	key := dst
	if n.perAddress {
		key, _, _ = net.SplitHostPort(dst)
	}
	p, ok := n.flows[key]
	if !ok {
		n.next += n.step
		p = n.next
		n.flows[key] = p
	}
	return natpredict.Observation{Dest: dst, ExtPort: p}, nil
}

func TestLinearPortSensitive(t *testing.T) {
	s := &takedaNAT{next: 40000, step: 2, flows: map[string]int{}}
	m, err := methods.MeasureLinear(t.Context(), s, "192.0.2.1", "192.0.2.2", 3478, 3479, 3)
	if err != nil || m.Sensitivity != methods.PortSensitive || m.Delta != 2 || !m.Consistent {
		t.Fatalf("%+v %v", m, err)
	}
	if m.Candidates[0] != 40010 || m.Candidates[2] != 40014 {
		t.Fatalf("candidates %v", m.Candidates)
	}
}

func TestLinearAddressSensitive(t *testing.T) {
	s := &takedaNAT{next: 40000, step: 1, perAddress: true, flows: map[string]int{}}
	m, err := methods.MeasureLinear(t.Context(), s, "192.0.2.1", "192.0.2.2", 3478, 3479, 1)
	if err != nil || m.Sensitivity != methods.AddressSensitive || m.Delta != 1 || m.Candidates[0] != 40003 {
		t.Fatalf("%+v %v", m, err)
	}
}

func TestLinearCone(t *testing.T) {
	s := &takedaNAT{next: 40000, step: 0, flows: map[string]int{}}
	m, err := methods.MeasureLinear(t.Context(), s, "192.0.2.1", "192.0.2.2", 3478, 3479, 1)
	if !errors.Is(err, methods.ErrNoDelta) || m.Sensitivity != methods.Cone {
		t.Fatalf("%+v %v", m, err)
	}
}

func TestLinearExtrapolates(t *testing.T) {
	m := methods.NewLinear(natpredict.DefaultRange)
	for i, p := range []int{3000, 3000, 2997, 2994} {
		m.Update(Obs(i, Dest(i), p))
	}
	c := m.Candidates(Obs(4, "", 0), 2)
	if c[0].Port != 2991 || c[1].Port != 2988 {
		t.Fatalf("candidates %+v", c)
	}
	if m.Density(Obs(4, "", 2991)) != 1-0.3 || m.Density(Obs(4, "", 2992)) != 0 {
		t.Fatal("density")
	}
}
