// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

package tests

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/Warp-net/libp2p-nat-predict"
	"github.com/Warp-net/libp2p-nat-predict/dcutr"
)

// The model behind dcutr.Service, through Observe, ProbeNow and Prognosis.

const modelPort = 40000

func newModel(t *testing.T, prober dcutr.Prober) dcutr.Service {
	t.Helper()
	s := dcutr.New(t.Context(), dcutr.Config{Logger: slog.New(slog.DiscardHandler)}, prober)
	t.Cleanup(s.Close)
	return s
}

// feed observes ports 200 ms apart, from the from-th destination on.
func feed(t *testing.T, s dcutr.Service, from int, ports ...int) {
	t.Helper()
	for i, port := range ports {
		o := natpredict.Observation{
			Time:      Base.Add(time.Duration(from+i) * 200 * time.Millisecond),
			LocalPort: modelPort,
			Dest:      fmt.Sprintf("10.0.%d.1:6881", from+i),
			ExtPort:   port,
		}
		if err := s.Observe(t.Context(), dcutr.TCP, o); err != nil {
			t.Fatal(err)
		}
	}
}

func class(s dcutr.Service) natpredict.Class {
	return s.Prognosis(dcutr.TCP, Base, modelPort, 1).Class
}

func TestModelClassifies(t *testing.T) {
	cases := map[natpredict.Class][]int{
		natpredict.ClassPreserving:  {modelPort, modelPort, modelPort, modelPort},
		natpredict.ClassIndependent: {51000, 51000, 51000, 51000},
		natpredict.ClassSequential:  {60000, 60001, 60003, 60004, 60005},
		natpredict.ClassParity:      {60000, 60002, 60004, 60008, 60010},
		natpredict.ClassBlock:       {5200, 5310, 5150, 5260, 5199, 5377},
		natpredict.ClassRandom:      {5200, 61000, 33333, 1999, 45678, 20001},
	}
	for want, ports := range cases {
		s := newModel(t, nil)
		feed(t, s, 0, ports...)
		if got := class(s); got != want {
			t.Errorf("%s: got %s", want, got)
		}
	}
}

func TestModelPredictsSequential(t *testing.T) {
	s := newModel(t, nil)
	if f := s.Prognosis(dcutr.TCP, Base, modelPort, 8); f.Observations != 0 || f.Candidates != nil {
		t.Fatalf("a prognosis without mappings: %+v", f)
	}
	feed(t, s, 0, 20000, 20001, 20002, 20004, 20005)
	f := s.Prognosis(dcutr.TCP, Base.Add(1100*time.Millisecond), modelPort, 8)
	if f.Class != natpredict.ClassSequential || f.Candidates[0].Port != 20006 {
		t.Fatalf("class %s, top candidate %d", f.Class, f.Candidates[0].Port)
	}
	if f.Coverage < 0.7 || f.Coverage > 1 {
		t.Fatalf("coverage %.2f", f.Coverage)
	}
	if f.Observations != 5 || f.ObservedAt != Base.Add(800*time.Millisecond) {
		t.Fatalf("prognosis metadata %+v", f)
	}
}

func TestModelClassWeightDoesNotDependOnMethodCount(t *testing.T) {
	// several sequential methods against one per-destination: a single host
	// cannot tell them apart, so the prior of 0.15 against 0.05 decides
	s := newModel(t, nil)
	for i, port := range []int{20000, 20001, 20002, 20003, 20004} {
		o := Obs(i, "10.0.0.1:6881", port)
		if err := s.Observe(t.Context(), dcutr.TCP, o); err != nil {
			t.Fatal(err)
		}
	}
	f := s.Prognosis(dcutr.TCP, Base, modelPort, 1)
	if f.Class != natpredict.ClassSequential || f.Confidence < 0.7 || f.Confidence > 0.8 {
		t.Fatalf("class %s at %.2f, want sequential at 0.75", f.Class, f.Confidence)
	}
}

func TestModelRejectsAndDedups(t *testing.T) {
	s := newModel(t, nil)
	if err := s.Observe(t.Context(), dcutr.TCP, natpredict.Observation{ExtPort: 80}); !errors.Is(err, dcutr.ErrPortOutOfRange) {
		t.Fatalf("got %v, want ErrPortOutOfRange", err)
	}
	if err := s.Observe(t.Context(), "sctp", Obs(0, Dest(0), 20000)); err == nil {
		t.Fatal("an unknown transport was accepted")
	}
	o := natpredict.Observation{Time: Base, Dest: "10.0.0.1:6881", ExtPort: 20000}
	for range 3 {
		if err := s.Observe(t.Context(), dcutr.TCP, o); err != nil {
			t.Fatal(err)
		}
	}
	if f := s.Prognosis(dcutr.TCP, Base, 0, 1); f.Observations != 1 {
		t.Fatalf("a repeated mapping counted %d times", f.Observations)
	}
}

func resets(s dcutr.Service) uint64 {
	return s.Metrics().Get(dcutr.MetricResets, "transport", "tcp")
}

func TestModelResetsAfterRestart(t *testing.T) {
	s := newModel(t, nil)
	feed(t, s, 0, 20000, 20001, 20002, 20003, 20004, 20005, 20006, 20007)
	// the NAT restarted: two ports the model was sure it would not see
	feed(t, s, 8, 51234, 7000)
	if resets(s) != 1 || class(s) != natpredict.ClassUnknown {
		t.Fatalf("resets %d, class %s", resets(s), class(s))
	}
	feed(t, s, 10, 7001, 7002, 7003, 7004)
	if class(s) != natpredict.ClassSequential {
		t.Fatalf("class %s after relearning", class(s))
	}
}

func TestModelBurstDoesNotReset(t *testing.T) {
	s := newModel(t, nil)
	feed(t, s, 0, 20000, 20001, 20002, 20003, 20004)
	feed(t, s, 5, 20300, 20301, 20302) // one burst of foreign traffic
	if resets(s) != 0 {
		t.Fatal("a single burst reset the model")
	}
}

func TestModelScoresEveryMapping(t *testing.T) {
	s := newModel(t, nil)
	feed(t, s, 0, 20000, 20001, 20002, 20003)
	m := s.Metrics()
	evaluated := m.Get(dcutr.MetricEvaluated, "source", "observation", "transport", "tcp")
	top1 := m.Get(dcutr.MetricTop1Hit, "source", "observation", "transport", "tcp")
	if evaluated != 3 || top1 < 1 {
		t.Fatalf("evaluated %d, top-1 hits %d", evaluated, top1)
	}
}

// listProber answers from a sequential NAT; the target "lost" never answers.
type listProber struct {
	mx      sync.Mutex
	targets []string
	next    int
}

func (p *listProber) ProbeTargets(context.Context, int) ([]string, error) {
	return p.targets, nil
}

func (p *listProber) Probe(_ context.Context, dst string) (natpredict.Observation, error) {
	if dst == "lost" {
		return natpredict.Observation{}, errors.New("timeout")
	}
	p.mx.Lock()
	defer p.mx.Unlock()
	p.next++
	return natpredict.Observation{Time: time.Now(), LocalPort: 6881, Dest: dst, ExtPort: 30000 + p.next}, nil
}

func TestProbeNowRunsOneSeries(t *testing.T) {
	if _, _, err := newModel(t, nil).ProbeNow(t.Context()); err == nil {
		t.Fatal("ProbeNow without a prober")
	}
	p := &listProber{targets: []string{"10.0.0.1:1", "lost", "10.0.0.2:1", "10.0.0.3:1", "10.0.0.4:1"}}
	s := newModel(t, p)
	sent, answered, err := s.ProbeNow(t.Context())
	if err != nil || sent != 5 || answered != 4 {
		t.Fatalf("sent %d, answered %d, err %v", sent, answered, err)
	}
	f := s.Prognosis(dcutr.UDP, time.Now(), 6881, 1)
	if f.Class != natpredict.ClassSequential || f.Candidates[0].Port != 30005 {
		t.Fatalf("UDP prognosis %+v", f)
	}
	if s.Metrics().Get(dcutr.MetricProbePackets) != 5 {
		t.Fatalf("metrics %s", s.Metrics())
	}
}

func TestProbeNowStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s := newModel(t, &listProber{targets: []string{"10.0.0.1:1", "10.0.0.2:1"}})
	if _, _, err := s.ProbeNow(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
}

func Example() {
	ctx := context.Background()
	s := dcutr.New(ctx, dcutr.Config{Logger: slog.New(slog.DiscardHandler)}, nil)
	defer s.Close()
	for i, port := range []int{30000, 30001, 30002, 30004, 30005} {
		_ = s.Observe(ctx, dcutr.TCP, natpredict.Observation{
			Time:      Base.Add(time.Duration(i) * 200 * time.Millisecond),
			LocalPort: 4001,
			Dest:      fmt.Sprintf("198.51.100.%d:4001", i+1),
			ExtPort:   port,
		})
	}
	f := s.Prognosis(dcutr.TCP, Base.Add(time.Second), 4001, 4)
	fmt.Println(f.Class, f.Candidates[0].Port)
	// Output: sequential 30006
}
