// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

package tests

import (
	"github.com/Warp-net/libp2p-nat-predict"
	"github.com/Warp-net/libp2p-nat-predict/methods"
)

// Methods are the methods the matrix runs one by one, next to the mixture.
func Methods(rng natpredict.PortRange) []natpredict.Method {
	return []natpredict.Method{
		methods.NewPreservation(rng),
		methods.NewLinear(rng),
		methods.NewJump(rng),
		methods.NewCounter(rng),
		methods.NewPoisson(rng, 1),
		methods.NewPoisson(rng, 2),
		methods.NewPortBlock(rng, BlockSize),
	}
}

func MethodNames() []string {
	ms := Methods(natpredict.DefaultRange)
	names := make([]string, len(ms))
	for i, m := range ms {
		names[i] = m.Name()
	}
	return names
}
