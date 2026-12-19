// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

package tests

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/Warp-net/libp2p-nat-predict/dcutr"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
	"github.com/stretchr/testify/require"
)

func rateLimited(s dcutr.Service, what string) uint64 {
	return s.Metrics().Get(dcutr.MetricRateLimited, "what", what)
}

func TestProbeNowKeepsTheGap(t *testing.T) {
	cfg := dcutr.Config{Logger: slog.New(slog.DiscardHandler), ProbeGap: 300 * time.Millisecond}
	s := dcutr.New(t.Context(), cfg, &listProber{targets: []string{"10.0.0.1:1"}})
	t.Cleanup(s.Close)

	_, answered, err := s.ProbeNow(t.Context())
	require.NoError(t, err)
	require.Equal(t, 1, answered)
	_, _, err = s.ProbeNow(t.Context())
	require.ErrorIs(t, err, dcutr.ErrRateLimited)
	require.EqualValues(t, 1, rateLimited(s, "probe"))

	time.Sleep(350 * time.Millisecond)
	_, _, err = s.ProbeNow(t.Context())
	require.NoError(t, err)
}

func TestFetchIsLimitedPerPeer(t *testing.T) {
	a := newHost(t)
	cfg := dcutr.Config{ListenPort: listenPort, FetchRate: 0.01, FetchBurst: 2}
	s, _ := startService(t, a, cfg, nil)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	b, c := newHost(t), newHost(t)
	for _, h := range []interface {
		Connect(context.Context, peer.AddrInfo) error
	}{b, c} {
		require.NoError(t, h.Connect(ctx, peer.AddrInfo{ID: a.ID(), Addrs: a.Addrs()}))
	}
	for range 2 {
		_, err := dcutr.Fetch(ctx, b, a.ID(), dcutr.DefaultProtocol)
		require.NoError(t, err)
	}
	_, err := dcutr.Fetch(ctx, b, a.ID(), dcutr.DefaultProtocol)
	require.Error(t, err, "a third read within the burst")
	require.EqualValues(t, 1, rateLimited(s, "fetch"))

	_, err = dcutr.Fetch(ctx, c, a.ID(), dcutr.DefaultProtocol)
	require.NoError(t, err, "another peer has its own bucket")
}

func TestCandidateBudget(t *testing.T) {
	s, h, _ := learned(t, dcutr.Config{CandidateBudget: 10}, time.Second, sequentialPorts...)
	remote := speaker(t, h)
	require.Len(t, s.AddrFilter().FilterLocal(remote, []ma.Multiaddr{ownAddr}), 5, "first wave: 4 of 10 ports")
	require.Len(t, s.AddrFilter().FilterLocal(remote, []ma.Multiaddr{ownAddr}), 1, "second wave: 8 do not fit in 6")
	require.EqualValues(t, 1, fallbacks(s, dcutr.ReasonRateLimited))
	require.EqualValues(t, 1, rateLimited(s, "ports"))
	require.EqualValues(t, 4, s.Metrics().Get(dcutr.MetricCandidates))
}
