// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

package tests

import (
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/Warp-net/libp2p-nat-predict"
	"github.com/Warp-net/libp2p-nat-predict/dcutr"
	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/event"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
	"github.com/stretchr/testify/require"
)

const (
	listenPort = 4001
	extAddr    = "81.0.0.7"
)

type fakeConn struct {
	network.Conn

	local, remote ma.Multiaddr
	stat          network.ConnStats
}

func (c fakeConn) LocalMultiaddr() ma.Multiaddr  { return c.local }
func (c fakeConn) RemoteMultiaddr() ma.Multiaddr { return c.remote }
func (c fakeConn) Stat() network.ConnStats       { return c.stat }

// identified is what identify reports for the i-th connection: our NAT
// mapped local to extPort.
func identified(i, local, extPort int, dir network.Direction) event.EvtPeerIdentificationCompleted {
	opened := time.Now().Add(time.Duration(i-10) * 300 * time.Millisecond)
	return identifiedAt(peer.ID(fmt.Sprintf("peer-%d", i)), i, local, extPort, dir, opened)
}

func identifiedAt(
	p peer.ID, i, local, extPort int, dir network.Direction, opened time.Time,
) event.EvtPeerIdentificationCompleted {
	var stat network.ConnStats
	stat.Direction = dir
	stat.Opened = opened
	return event.EvtPeerIdentificationCompleted{
		Peer: p,
		Conn: fakeConn{
			local:  ma.StringCast(fmt.Sprintf("/ip4/192.168.1.10/tcp/%d", local)),
			remote: ma.StringCast(fmt.Sprintf("/ip4/198.51.100.%d/tcp/4001", 1+i)),
			stat:   stat,
		},
		ObservedAddr: ma.StringCast(fmt.Sprintf("/ip4/%s/tcp/%d", extAddr, extPort)),
	}
}

func newHost(t *testing.T) host.Host {
	t.Helper()
	h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = h.Close() })
	return h
}

// startService runs a service on h and returns an emitter of identify events.
func startService(t *testing.T, h host.Host, cfg dcutr.Config, prober dcutr.Prober) (dcutr.Service, event.Emitter) {
	t.Helper()
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	s := dcutr.New(t.Context(), cfg, prober)
	t.Cleanup(s.Close)
	require.NoError(t, s.Run(h))
	em, err := h.EventBus().Emitter(new(event.EvtPeerIdentificationCompleted))
	require.NoError(t, err)
	t.Cleanup(func() { _ = em.Close() })
	return s, em
}

func tcpObservations(s dcutr.Service) uint64 {
	return s.Metrics().Get(dcutr.MetricObservations, "transport", "tcp")
}

func TestDcutrObserveTCPAndAdvertise(t *testing.T) {
	s, em := startService(t, newHost(t), dcutr.Config{ListenPort: listenPort}, nil)

	require.NoError(t, em.Emit(identified(0, 51515, 30000, network.DirOutbound))) // not from the listen port
	require.NoError(t, em.Emit(identified(1, listenPort, 30000, network.DirInbound)))
	for i, port := range []int{30000, 30001, 30002, 30004, 30005, 30006} {
		require.NoError(t, em.Emit(identified(i, listenPort, port, network.DirOutbound)))
	}
	require.Eventually(t, func() bool { return tcpObservations(s) == 6 }, 5*time.Second, 20*time.Millisecond)
	require.Equal(t, natpredict.ClassSequential, tcpClass(s))

	own := ma.StringCast("/ip4/" + extAddr + "/tcp/4001")
	out := s.AddrFilter().FilterLocal("remote", []ma.Multiaddr{own})
	require.Len(t, out, 5)
	require.Equal(t, "/ip4/"+extAddr+"/tcp/30007", out[1].String())
}

// seqProber is a Mainline-like sampler behind a sequential NAT.
type seqProber struct {
	mx   sync.Mutex
	next int
}

func (p *seqProber) ProbeTargets(_ context.Context, n int) ([]string, error) {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("198.51.100.%d:6881", 1+i%250)
	}
	return out, nil
}

func (p *seqProber) Probe(_ context.Context, dst string) (natpredict.Observation, error) {
	p.mx.Lock()
	defer p.mx.Unlock()
	p.next++
	return natpredict.Observation{
		Time: time.Now(), LocalPort: 6881, Dest: dst,
		ExtIP: netip.MustParseAddr(extAddr), ExtPort: 20000 + p.next,
	}, nil
}

// tcpClass is the class the TCP model settled on.
func tcpClass(s dcutr.Service) natpredict.Class {
	return s.Prognosis(dcutr.TCP, time.Now(), listenPort, 1).Class
}

func TestDcutrUDPClassBecomesTCPPrior(t *testing.T) {
	cfg := dcutr.Config{ListenPort: listenPort, ProbeInterval: time.Hour}
	lent, _ := startService(t, newHost(t), cfg, &seqProber{})
	require.Eventually(t, func() bool {
		return lent.Metrics().Get(dcutr.MetricProbePackets) == 8
	}, 10*time.Second, 50*time.Millisecond, "one series of 8 answered probes")
	require.Equal(t, natpredict.ClassSequential, lent.Prognosis(dcutr.UDP, time.Now(), 6881, 1).Class)

	// three TCP mappings with a burst in between: the UDP class makes the
	// TCP model surer than it is on its own
	alone, _ := startService(t, newHost(t), dcutr.Config{ListenPort: listenPort}, nil)
	for _, s := range []dcutr.Service{lent, alone} {
		for i, port := range []int{30000, 30001, 30004} {
			require.NoError(t, s.Observe(t.Context(), dcutr.TCP, Obs(i, Dest(i), port)))
		}
	}
	at := Base.Add(time.Second)
	withPrior := lent.Prognosis(dcutr.TCP, at, listenPort, 8)
	without := alone.Prognosis(dcutr.TCP, at, listenPort, 8)
	require.Equal(t, natpredict.ClassSequential, withPrior.Class)
	require.Greater(t, withPrior.Confidence, without.Confidence)
}

func TestDcutrProtocolServesPrognosis(t *testing.T) {
	a, b := newHost(t), newHost(t)
	s, em := startService(t, a, dcutr.Config{ListenPort: listenPort}, nil)
	for i, port := range []int{30000, 30001, 30002, 30003} {
		require.NoError(t, em.Emit(identified(i, listenPort, port, network.DirOutbound)))
	}
	require.Eventually(t, func() bool { return tcpClass(s) == natpredict.ClassSequential }, 5*time.Second, 20*time.Millisecond)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	require.NoError(t, b.Connect(ctx, peer.AddrInfo{ID: a.ID(), Addrs: a.Addrs()}))
	m, err := dcutr.Fetch(ctx, b, a.ID(), dcutr.DefaultProtocol)
	require.NoError(t, err)
	require.Equal(t, natpredict.ClassSequential, m.Class)
	require.Equal(t, extAddr, m.IP)
	require.Len(t, m.Candidates, 8)
	require.Equal(t, 30004, m.Candidates[0].Port)
	require.NotZero(t, m.ObservedAtNs)

	require.Eventually(t, func() bool {
		protos, err := b.Peerstore().SupportsProtocols(a.ID(), dcutr.DefaultProtocol)
		return err == nil && len(protos) > 0
	}, 5*time.Second, 50*time.Millisecond, "identify advertises the protocol")
}
