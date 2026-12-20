// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

package tests

import (
	"crypto/rand"
	"strconv"
	"testing"
	"time"

	"github.com/Warp-net/libp2p-nat-predict/dcutr"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/event"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/protocol/holepunch"
	ma "github.com/multiformats/go-multiaddr"
	"github.com/stretchr/testify/require"
)

var ownAddr = ma.StringCast("/ip4/" + extAddr + "/tcp/4001")

func newPeerID(t *testing.T) peer.ID {
	t.Helper()
	_, pub, err := crypto.GenerateEd25519Key(rand.Reader)
	require.NoError(t, err)
	id, err := peer.IDFromPublicKey(pub)
	require.NoError(t, err)
	return id
}

// speaker is a peer that identify saw speaking the natpredict protocol.
func speaker(t *testing.T, h host.Host) peer.ID {
	t.Helper()
	id := newPeerID(t)
	require.NoError(t, h.Peerstore().AddProtocols(id, dcutr.DefaultProtocol))
	return id
}

// learned runs a service on a fresh host and feeds it the TCP mappings of
// ports, opened 300 ms apart and ending age ago.
func learned(t *testing.T, cfg dcutr.Config, age time.Duration, ports ...int) (dcutr.Service, host.Host, event.Emitter) {
	t.Helper()
	h := newHost(t)
	cfg.ListenPort = listenPort
	s, em := startService(t, h, cfg, nil)
	end := time.Now().Add(-age)
	for i, port := range ports {
		opened := end.Add(time.Duration(i-len(ports)+1) * 300 * time.Millisecond)
		require.NoError(t, em.Emit(identifiedAt(newPeerID(t), i, listenPort, port, network.DirOutbound, opened)))
	}
	require.Eventually(t, func() bool { return tcpObservations(s) == uint64(len(ports)) },
		5*time.Second, 20*time.Millisecond)
	return s, h, em
}

func fallbacks(s dcutr.Service, reason string) uint64 {
	return s.Metrics().Get(dcutr.MetricRelayFallback, "reason", reason)
}

var (
	sequentialPorts = []int{30000, 30001, 30002, 30003, 30004, 30005}
	randomPorts     = []int{5200, 61000, 33333, 1999, 45678, 20001}
	blockPorts      = []int{5200, 5310, 5150, 5260, 5199, 5377}
)

func TestDcutrWavesWiden(t *testing.T) {
	s, h, _ := learned(t, dcutr.Config{SprayBudget: 16}, time.Second, sequentialPorts...)
	remote := speaker(t, h)
	sizes := make([]int, 0, 4)
	for range 4 {
		sizes = append(sizes, len(s.AddrFilter().FilterLocal(remote, []ma.Multiaddr{ownAddr}))-1)
	}
	require.Equal(t, []int{4, 8, 16, 16}, sizes)
	require.EqualValues(t, 44, s.Metrics().Get(dcutr.MetricCandidates))

	out := s.AddrFilter().FilterLocal(speaker(t, h), []ma.Multiaddr{ownAddr})
	require.True(t, out[0].Equal(ownAddr))
	require.Equal(t, "/ip4/"+extAddr+"/tcp/30006", out[1].String())
}

func TestDcutrLegacyPeerGetsTheFirstWave(t *testing.T) {
	s, _, _ := learned(t, dcutr.Config{SprayBudget: 64}, time.Second, sequentialPorts...)
	legacy := newPeerID(t)
	for range 3 {
		require.Len(t, s.AddrFilter().FilterLocal(legacy, nil), 4)
	}
}

func TestDcutrFallbacks(t *testing.T) {
	cases := []struct {
		reason string
		age    time.Duration
		ports  []int
	}{
		{dcutr.ReasonNoData, 0, nil},
		{dcutr.ReasonStale, time.Hour, sequentialPorts},
		{dcutr.ReasonUnpredictable, time.Second, randomPorts},
		{dcutr.ReasonLowCoverage, time.Second, blockPorts},
	}
	for _, c := range cases {
		s, h, _ := learned(t, dcutr.Config{}, c.age, c.ports...)
		require.Empty(t, s.AddrFilter().FilterLocal(speaker(t, h), nil), c.reason)
		require.EqualValues(t, 1, fallbacks(s, c.reason), "%s: %s", c.reason, s.Metrics())
	}

	s, h, _ := learned(t, dcutr.Config{}, time.Second, 51000, 51000, 51000, 51000)
	require.Empty(t, s.AddrFilter().FilterLocal(speaker(t, h), nil))
	for _, reason := range []string{dcutr.ReasonNoData, dcutr.ReasonStale, dcutr.ReasonLowCoverage, dcutr.ReasonUnpredictable} {
		require.Zero(t, fallbacks(s, reason), "a cone NAT needs no prognosis and no fallback")
	}
	require.Zero(t, s.Metrics().Get(dcutr.MetricCandidates))
}

func TestDcutrSprayOnRandomNeedsBudgetAndProtocol(t *testing.T) {
	s, h, _ := learned(t, dcutr.Config{SprayBudget: 32}, time.Second, randomPorts...)
	require.Len(t, s.AddrFilter().FilterLocal(speaker(t, h), nil), 32)
	require.Empty(t, s.AddrFilter().FilterLocal(newPeerID(t), nil))
	require.EqualValues(t, 1, fallbacks(s, dcutr.ReasonUnpredictable))
}

func TestDcutrConfirmAndFailed(t *testing.T) {
	s, h, em := learned(t, dcutr.Config{}, time.Second, sequentialPorts...)

	a := speaker(t, h)
	out := s.AddrFilter().FilterLocal(a, nil)
	third, err := out[2].ValueForProtocol(ma.P_TCP)
	require.NoError(t, err)
	port, err := strconv.Atoi(third)
	require.NoError(t, err)
	// the punched connection shows the port our NAT really allocated
	require.NoError(t, em.Emit(identifiedAt(a, 99, 51515, port, network.DirInbound, time.Now())))
	require.Eventually(t, func() bool {
		return s.Metrics().Get(dcutr.MetricTop8Hit, "source", "punch") == 1
	}, 5*time.Second, 20*time.Millisecond)
	require.Zero(t, s.Metrics().Get(dcutr.MetricTop1Hit, "source", "punch"))

	b := speaker(t, h)
	s.AddrFilter().FilterLocal(b, nil)
	tracer := s.Tracer(nil)
	tracer.Trace(&holepunch.Event{Remote: b, Evt: &holepunch.EndHolePunchEvt{Success: false}})
	tracer.Trace(&holepunch.Event{Remote: newPeerID(t), Evt: &holepunch.EndHolePunchEvt{Success: false}})
	require.EqualValues(t, 1, fallbacks(s, dcutr.ReasonPunchFailed))
}
