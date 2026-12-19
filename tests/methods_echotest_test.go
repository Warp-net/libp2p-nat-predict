// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

package tests

import (
	"context"
	"errors"
	"testing"

	"github.com/Warp-net/libp2p-nat-predict"
	"github.com/Warp-net/libp2p-nat-predict/methods"
)

func TestEchoTestPredict(t *testing.T) {
	if p := methods.EchoTestPredict(1200, 1202, natpredict.DefaultRange); p != 1201 {
		t.Fatalf("predicted %d, want 1201", p)
	}
	if p := methods.EchoTestPredict(65534, 1025, natpredict.DefaultRange); p != 65535 {
		t.Fatalf("predicted %d across the wrap", p)
	}
}

func TestEchoTestSandwich(t *testing.T) {
	next := 40000
	nat := &FakeNAT{Allocate: func(int) int { next++; return next }}
	var punched int
	r, err := methods.EchoTest(t.Context(), nat.Opener(), "192.0.2.1:3544", "192.0.2.2:3544",
		func(_ context.Context, s natpredict.Socket) error {
			o, err := s.Probe(t.Context(), "198.51.100.7:4001")
			punched = o.ExtPort
			return err
		})
	if err != nil || r.Predicted != punched || r.Gap != 2 {
		t.Fatalf("%+v, punch got %d, err %v", r, punched, err)
	}
}

func TestEchoTestCone(t *testing.T) {
	nat := &FakeNAT{Allocate: func(int) int { return 40000 }}
	_, err := methods.EchoTest(t.Context(), nat.Opener(), "a:1", "b:1", func(context.Context, natpredict.Socket) error { return nil })
	if !errors.Is(err, methods.ErrNotSequential) {
		t.Fatalf("err %v", err)
	}
}
