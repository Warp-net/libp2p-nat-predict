// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

package tests

import (
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/Warp-net/libp2p-nat-predict/methods"
	"golang.org/x/net/ipv4"
)

// ICMP and IP numbers the fake routers use.
const (
	icmpTimeExceeded = 11
	protoUDP         = 17
)

// timeExceeded builds an ICMP Time Exceeded quoting a UDP packet.
func timeExceeded(withOuter bool, src, dst netip.AddrPort) []byte {
	inner := make([]byte, 28)
	inner[0] = 0x45
	inner[9] = protoUDP
	s, d := src.Addr().As4(), dst.Addr().As4()
	copy(inner[12:16], s[:])
	copy(inner[16:20], d[:])
	binary.BigEndian.PutUint16(inner[20:22], src.Port())
	binary.BigEndian.PutUint16(inner[22:24], dst.Port())
	msg := append([]byte{icmpTimeExceeded, 0, 0, 0, 0, 0, 0, 0}, inner...)
	if !withOuter {
		return msg
	}
	outer := make([]byte, 20)
	outer[0] = 0x45
	return append(outer, msg...)
}

func TestParseTimeExceeded(t *testing.T) {
	src := netip.MustParseAddrPort("203.0.113.7:40123")
	dst := netip.MustParseAddrPort("198.51.100.1:6881")
	for _, outer := range []bool{false, true} {
		q, err := methods.ParseTimeExceeded(timeExceeded(outer, src, dst))
		if err != nil || q.Src != src || q.Dst != dst || q.Protocol != protoUDP {
			t.Fatalf("outer %v: %+v %v", outer, q, err)
		}
	}
	if _, err := methods.ParseTimeExceeded([]byte{3, 3, 0, 0, 0, 0, 0, 0}); !errors.Is(err, methods.ErrNotTimeExceeded) {
		t.Fatalf("err %v", err)
	}
	if _, err := methods.ParseTimeExceeded(timeExceeded(false, src, dst)[:20]); !errors.Is(err, methods.ErrTruncated) {
		t.Fatalf("err %v", err)
	}
}

// icmpConn replays one message as if a router sent it.
type icmpConn struct {
	net.PacketConn

	msg  []byte
	from net.Addr
	done bool
}

func (c *icmpConn) ReadFrom(b []byte) (int, net.Addr, error) {
	if c.done {
		return 0, nil, errors.New("timeout")
	}
	c.done = true
	return copy(b, c.msg), c.from, nil
}

func (c *icmpConn) SetReadDeadline(time.Time) error { return nil }

func listenUDP(t *testing.T) *net.UDPConn {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestLowTTLLeakAndRevert(t *testing.T) {
	udp, sink := listenUDP(t), listenUDP(t)
	local := uint16(udp.LocalAddr().(*net.UDPAddr).Port) //nolint:gosec // a port
	dst := sink.LocalAddr().(*net.UDPAddr).AddrPort()
	router := &net.IPAddr{IP: net.IPv4(100, 64, 0, 1)}

	leaky := &methods.LowTTLProber{UDP: udp, ICMP: &icmpConn{
		msg: timeExceeded(false, netip.MustParseAddrPort("203.0.113.7:40123"), dst), from: router,
	}}
	o, err := leaky.Probe(t.Context(), dst.String())
	if err != nil || o.ExtPort != 40123 || o.ExtIP.String() != "203.0.113.7" {
		t.Fatalf("%+v %v", o, err)
	}

	compliant := &methods.LowTTLProber{UDP: udp, ICMP: &icmpConn{
		msg: timeExceeded(false, netip.AddrPortFrom(netip.MustParseAddr("192.168.1.10"), local), dst), from: router,
	}}
	if _, err := compliant.Probe(t.Context(), dst.String()); !errors.Is(err, methods.ErrReverted) {
		t.Fatalf("err %v", err)
	}
}

func TestLowTTLOpen(t *testing.T) {
	udp, sink := listenUDP(t), listenUDP(t)
	before, err := ipv4.NewConn(udp).TTL()
	if err != nil {
		t.Fatal(err)
	}
	port := sink.LocalAddr().(*net.UDPAddr).Port
	n, err := methods.LowTTLOpen(udp, netip.MustParseAddr("127.0.0.1"), []int{port, port}, methods.KellerDropTTL, []byte("x"))
	if err != nil || n != 2 {
		t.Fatalf("sent %d, %v", n, err)
	}
	_ = sink.SetReadDeadline(time.Now().Add(time.Second))
	if _, _, err := sink.ReadFrom(make([]byte, 8)); err != nil {
		t.Fatalf("loopback packet with TTL %d lost: %v", methods.KellerDropTTL, err)
	}
	if after, _ := ipv4.NewConn(udp).TTL(); after != before {
		t.Fatalf("TTL %d after, %d before", after, before)
	}
}
