// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

package tests

import (
	"errors"
	"testing"

	"github.com/Warp-net/libp2p-nat-predict/methods"
)

func TestSourcePortFollowsTheOffset(t *testing.T) {
	nat := &FakeNAT{Allocate: func(local int) int { return local + 1000 }}
	r, err := methods.ChangeSourcePort(t.Context(), nat.Opener(), Dest(0), 30000, 5)
	if err != nil || r.LocalPort != 29000 || r.Tries != 2 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestSourcePortGivesUp(t *testing.T) {
	nat := &FakeNAT{Allocate: func(int) int { return 2000 }}
	if _, err := methods.ChangeSourcePort(t.Context(), nat.Opener(), Dest(0), 30000, 4); !errors.Is(err, methods.ErrSourcePortNotFound) {
		t.Fatalf("err %v", err)
	}
	if nat.Flows != 4 {
		t.Fatalf("opened %d sockets, budget 4", nat.Flows)
	}
}
