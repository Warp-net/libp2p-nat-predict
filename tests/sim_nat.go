// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

// The simulator: NAT port allocators to validate the prognosis against.

package tests

import (
	"fmt"
	"math/rand/v2"
	"net"

	"github.com/Warp-net/libp2p-nat-predict"
)

type Policy string

const (
	PolicyPreserving     Policy = "preserving"
	PolicySequential     Policy = "sequential"
	PolicyParity         Policy = "parity"
	PolicyJump           Policy = "jump"
	PolicyPerDestination Policy = "per_destination"
	PolicyBlock          Policy = "block"
	PolicyRandom         Policy = "random"
)

var Policies = []Policy{
	PolicyPreserving, PolicySequential, PolicyParity, PolicyJump, PolicyPerDestination, PolicyBlock, PolicyRandom,
}

// BlockSize is the CGN block the block policy hands to one subscriber.
const BlockSize = 256

// The jump policy is a third-order jump function: three ports in a row,
// then a skip, JumpCycle ports further every JumpOrder mappings.
const (
	JumpOrder = 3
	JumpCycle = 7
)

// NAT is an endpoint-dependent NAT: every new (local port, destination) pair
// gets its own mapping.
type SimNAT struct {
	policy   Policy
	rng      natpredict.PortRange
	r        *rand.Rand
	mappings map[string]int
	used     map[int]struct{}
	counter  [2]int
	jumpBase int
	jumpN    int
	perDest  map[string]int
	block    int
	inBlock  int
}

func NewSimNAT(policy Policy, seed uint64) *SimNAT {
	r := rand.New(rand.NewPCG(seed, 0x6e6174)) //nolint:gosec // a simulation
	rng := natpredict.DefaultRange
	n := &SimNAT{
		policy:   policy,
		rng:      rng,
		r:        r,
		mappings: map[string]int{},
		used:     map[int]struct{}{},
		perDest:  map[string]int{},
	}
	start := rng.Lo + r.IntN(rng.Size()-1)
	n.counter[0] = start - start%2 // parity NATs keep the parity of the local port
	n.counter[1] = n.counter[0] + 1
	n.jumpBase = start
	n.newBlock()
	return n
}

// Map returns the mapping of a flow, allocating one for a new flow.
func (n *SimNAT) Map(localPort int, dst string) int {
	key := fmt.Sprintf("%d>%s", localPort, dst)
	if p, ok := n.mappings[key]; ok {
		return p
	}
	p := n.allocate(localPort, dst)
	n.mappings[key] = p
	n.used[p] = struct{}{}
	return p
}

// Foreign allocates a mapping for another host behind the same NAT.
func (n *SimNAT) Foreign() {
	n.Map(n.rng.Lo+n.r.IntN(n.rng.Size()), fmt.Sprintf("198.51.%d.%d:%d", n.r.IntN(256), n.r.IntN(256), 1+n.r.IntN(65535)))
}

func (n *SimNAT) allocate(localPort int, dst string) int {
	switch n.policy {
	case PolicyPreserving:
		return localPort
	case PolicySequential:
		n.counter[0] = n.next(n.counter[0], 1)
		return n.counter[0]
	case PolicyParity:
		i := localPort % 2
		n.counter[i] = n.next(n.counter[i], 2)
		return n.counter[i]
	case PolicyJump:
		for {
			n.jumpN++
			p := n.rng.Add(n.jumpBase, JumpCycle*(n.jumpN/JumpOrder)+n.jumpN%JumpOrder)
			if _, ok := n.used[p]; !ok {
				return p
			}
		}
	case PolicyPerDestination:
		host, _, _ := net.SplitHostPort(dst)
		p, ok := n.perDest[host]
		if !ok {
			p = n.rng.Lo + n.r.IntN(n.rng.Size())
		}
		p = n.next(p, 1)
		n.perDest[host] = p
		return p
	case PolicyBlock:
		if n.inBlock >= BlockSize {
			n.newBlock()
		}
		for tries := 0; ; tries++ {
			if tries == 4*BlockSize {
				// the block filled up before this subscriber's share did
				n.newBlock()
				tries = 0
			}
			p := n.block + n.r.IntN(BlockSize)
			if _, ok := n.used[p]; !ok {
				n.inBlock++
				return p
			}
		}
	default:
		for {
			p := n.rng.Lo + n.r.IntN(n.rng.Size())
			if _, ok := n.used[p]; !ok {
				return p
			}
		}
	}
}

// next is the first free port after p in steps of step.
func (n *SimNAT) next(p, step int) int {
	for {
		p = n.rng.Add(p, step)
		if _, ok := n.used[p]; !ok {
			return p
		}
	}
}

func (n *SimNAT) newBlock() {
	blocks := (n.rng.Hi + 1 - n.rng.Lo) / BlockSize
	n.block = n.rng.Lo + n.r.IntN(blocks)*BlockSize
	n.inBlock = 0
}
