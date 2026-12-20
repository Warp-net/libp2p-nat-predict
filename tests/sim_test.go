// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

package tests

import (
	"strings"
	"testing"
	"time"
)

const (
	trials = 200
	seed   = 42
)

func TestMatrix(t *testing.T) {
	var sb strings.Builder
	scenarios := Matrix(8, 100*time.Millisecond)
	results := make([]Result, 0, len(scenarios))
	for _, sc := range scenarios {
		r := Run(sc, trials, seed)
		results = append(results, r)
		checkResult(t, r)
	}
	if err := WriteTable(&sb, results); err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + sb.String())
}

func checkResult(t *testing.T, r Result) {
	t.Helper()
	name := func() string {
		return string(r.Policy) + "/" + r.Interval.String() + "/" + string(r.Dst)
	}
	if r.Noise == 0 && r.ClassAcc < 0.9 {
		t.Errorf("%s: class accuracy %.2f without noise, want >= 0.9", name(), r.ClassAcc)
	}
	switch r.Policy {
	case PolicyPreserving:
		if r.Mixture.Top1 < 0.99 {
			t.Errorf("%s: top-1 %.2f, want >= 0.99", name(), r.Mixture.Top1)
		}
	case PolicySequential, PolicyParity, PolicyJump:
		if r.Noise <= 5 && r.Mixture.Top8 < 0.6 {
			t.Errorf("%s noise %g: top-8 %.2f, want >= 0.6", name(), r.Noise, r.Mixture.Top8)
		}
		if r.Dst == DstDistinct && r.ClassAcc < 0.9 {
			t.Errorf("%s noise %g: class accuracy %.2f, want >= 0.9", name(), r.Noise, r.ClassAcc)
		}
		if lin := r.Method("linear"); r.Mixture.Top1+0.02 < lin.Top1 {
			t.Errorf("%s noise %g: top-1 %.2f below linear %.2f", name(), r.Noise, r.Mixture.Top1, lin.Top1)
		}
	case PolicyBlock:
		if r.Mixture.Top64 < 0.15 {
			t.Errorf("%s noise %g: top-64 %.2f, want >= 0.15", name(), r.Noise, r.Mixture.Top64)
		}
	case PolicyRandom:
		if r.Mixture.Top64 > 0.02 {
			t.Errorf("%s noise %g: top-64 %.2f on a random allocator", name(), r.Noise, r.Mixture.Top64)
		}
	}
}

// TestStaleness ages the prognosis: the drift term keeps a sequential SimNAT
// predictable long after linear extrapolation stops working.
func TestStaleness(t *testing.T) {
	var sb strings.Builder
	delays := []time.Duration{100 * time.Millisecond, time.Second, 5 * time.Second, 30 * time.Second}
	results := make([]Result, 0, len(delays))
	for _, delay := range delays {
		sc := Scenario{Policy: PolicySequential, Noise: 5, Interval: 500 * time.Millisecond, Dst: DstDistinct, Probes: 8, Delay: delay}
		r := Run(sc, trials, seed)
		results = append(results, r)
		if lin := r.Method("linear"); r.Mixture.Top64 < lin.Top64 {
			t.Errorf("delay %s: top-64 %.2f below linear %.2f", delay, r.Mixture.Top64, lin.Top64)
		}
	}
	if err := WriteTable(&sb, results); err != nil {
		t.Fatal(err)
	}
	t.Log("delay 0.1s / 1s / 5s / 30s\n" + sb.String())
}
