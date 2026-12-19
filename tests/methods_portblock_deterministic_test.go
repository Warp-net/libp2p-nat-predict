// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

package tests

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/Warp-net/libp2p-nat-predict"
	"github.com/Warp-net/libp2p-nat-predict/methods"
)

func TestRFC7422Example(t *testing.T) {
	// R = 1024, C = 14, D = 2: 4032 ports a subscriber, dynamic 57472–65535
	c := methods.RFC7422{Reserved: 1024, Ratio: 14, Dynamic: 2}
	if c.PortsPerUser() != 4032 {
		t.Fatalf("ports per user %d", c.PortsPerUser())
	}
	if out, b := c.Block(1); out != 0 || b != (natpredict.PortRange{Lo: 5056, Hi: 9087}) {
		t.Fatalf("user 1: outside %d, %+v", out, b)
	}
	if out, b := c.Block(14); out != 1 || b.Lo != 1024 {
		t.Fatalf("user 14: outside %d, %+v", out, b)
	}
	if d := c.DynamicPool(); d != (natpredict.PortRange{Lo: 57472, Hi: 65535}) {
		t.Fatalf("dynamic %+v", d)
	}
}

func TestCiscoExample(t *testing.T) {
	c := methods.Cisco{Start: 2048, PortLimit: 2048}
	if _, b := c.Block(0); b != (natpredict.PortRange{Lo: 2048, Hi: 4095}) {
		t.Fatalf("first %+v", b)
	}
	if _, b := c.Block(1); b != (natpredict.PortRange{Lo: 4096, Hi: 6143}) {
		t.Fatalf("second %+v", b)
	}
}

func TestJuniper(t *testing.T) {
	j := methods.Juniper{
		BasePrivate: netip.MustParseAddr("10.1.1.0"), Private: 256,
		BasePublic: netip.MustParseAddr("32.32.32.1"), Public: 4,
		BlockSize: 249,
	}
	// 64 private addresses per public one, 64·249 ports each
	pub, b, err := j.Map(netip.MustParseAddr("10.1.1.250"))
	if err != nil || pub.String() != "32.32.32.4" || b.Lo != 1024+62250%15936 || b.Size() != 249 {
		t.Fatalf("%s %+v %v", pub, b, err)
	}
	if _, _, err := j.Map(netip.MustParseAddr("10.1.2.0")); !errors.Is(err, methods.ErrOutside) {
		t.Fatalf("err %v", err)
	}
	j.BlockSize = 0
	if _, b, _ := j.Map(netip.MustParseAddr("10.1.1.1")); b.Size() != 64512/64 {
		t.Fatalf("default block %+v", b)
	}
}

func TestSequentialBlock(t *testing.T) {
	m := methods.NewPortBlockWith(natpredict.DefaultRange, methods.PortBlockConfig{Size: 128, Start: methods.AlignedBlockStart(128), Sequential: true})
	if methods.AlignedBlockStart(128) != 1024 || methods.AlignedBlockStart(249) != 1245 {
		t.Fatal("alignment")
	}
	for i, p := range []int{5130, 5131, 5133} {
		m.Update(Obs(i, Dest(i), p))
	}
	c := m.Candidates(Obs(3, "", 0), 3)
	if c[0].Port != 5134 || c[1].Port != 5135 || c[0].Score <= c[1].Score {
		t.Fatalf("candidates %+v", c)
	}
}
