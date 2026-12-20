// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

package tests

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math"
	"math/rand/v2"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/Warp-net/libp2p-nat-predict"
	"github.com/Warp-net/libp2p-nat-predict/dcutr"
)

type DstMode string

const (
	// DstDistinct probes four servers in turn, a new port on each every time.
	DstDistinct DstMode = "distinct"
	// DstSingle probes new ports of a single server.
	DstSingle DstMode = "single"
)

const (
	Depth     = 64
	localPort = 40000
	punchDest = "192.0.2.1:4001"
)

var extIP = netip.MustParseAddr("203.0.113.1")

type Scenario struct {
	Policy   Policy
	Noise    float64 // foreign allocations per second
	Interval time.Duration
	Dst      DstMode
	Probes   int
	Delay    time.Duration // last probe to the punch
	Series   int           // probe series SeriesGap apart, 0 for one
}

// SeriesGap is the pause between two probe series: a node probes its NAT
// again every ten minutes.
const SeriesGap = 10 * time.Minute

type Rates struct {
	Top1, Top8, Top64 float64
}

// MethodRates is how one method does on its own.
type MethodRates struct {
	Name string
	Rates
}

type Result struct {
	Scenario
	Trials   int
	Mixture  Rates
	MeanRank float64 // of the mixture, a miss counts as Depth+1
	ClassAcc float64
	Packets  float64 // probes plus candidates sent until the hit, Depth on a miss
	Methods  []MethodRates
}

// Method is the result of one method, zero if it did not run.
func (r Result) Method(name string) Rates {
	for _, m := range r.Methods {
		if m.Name == name {
			return m.Rates
		}
	}
	return Rates{}
}

// Matrix is every policy × noise 0/5/20 per second × probe interval
// 0.2/0.5 s × both destination modes.
func Matrix(probes int, delay time.Duration) []Scenario {
	out := make([]Scenario, 0, len(Policies)*12)
	for _, p := range Policies {
		for _, noise := range []float64{0, 5, 20} {
			for _, iv := range []time.Duration{200 * time.Millisecond, 500 * time.Millisecond} {
				for _, d := range []DstMode{DstDistinct, DstSingle} {
					out = append(out, Scenario{Policy: p, Noise: noise, Interval: iv, Dst: d, Probes: probes, Delay: delay})
				}
			}
		}
	}
	return out
}

// Run plays trials of sc, each with a fresh NAT, a fresh mixture and a fresh
// instance of every method in Methods.
func Run(sc Scenario, trials int, seed uint64) Result {
	res := Result{Scenario: sc, Trials: trials}
	names := MethodNames()
	var (
		mix     [3]int
		methods = make([][3]int, len(names))
	)
	for i := range trials {
		t := runTrial(sc, seed, uint64(i)) //nolint:gosec // i >= 0
		count(&mix, t.rank)
		for j, r := range t.methodRanks {
			count(&methods[j], r)
		}
		rank := t.rank
		if rank == 0 {
			rank = Depth + 1
		}
		res.MeanRank += float64(rank)
		res.Packets += float64(sc.Probes + min(rank, Depth))
		if slices.Contains(expectedClass(sc), t.class) {
			res.ClassAcc++
		}
	}
	tr := float64(trials)
	res.Mixture = rates(mix, tr)
	for j, name := range names {
		res.Methods = append(res.Methods, MethodRates{Name: name, Rates: rates(methods[j], tr)})
	}
	res.MeanRank /= tr
	res.Packets /= tr
	res.ClassAcc /= tr
	return res
}

type trial struct {
	rank        int
	methodRanks []int
	class       natpredict.Class
}

func runTrial(sc Scenario, seed, i uint64) trial {
	ctx := context.Background()
	nat := NewSimNAT(sc.Policy, seed*1_000_003+i)
	r := rand.New(rand.NewPCG(seed, i)) //nolint:gosec // a simulation
	pred := dcutr.New(ctx, dcutr.Config{Logger: slog.New(slog.DiscardHandler)}, nil)
	defer pred.Close()
	methods := Methods(natpredict.DefaultRange)
	base := time.Unix(1_700_000_000, 0)

	var (
		now  time.Duration
		gap  = func(d time.Duration) { now += d; foreign(nat, r, sc.Noise*d.Seconds()) }
		dest = func(i int) string {
			if sc.Dst == DstSingle {
				return fmt.Sprintf("10.0.0.1:%d", 6881+i)
			}
			return fmt.Sprintf("10.0.0.%d:%d", 1+i%4, 6881+i)
		}
	)
	for i := range max(sc.Series, 1) * sc.Probes {
		switch {
		case i == 0:
		case i%sc.Probes == 0:
			gap(SeriesGap)
		default:
			gap(sc.Interval)
		}
		dst := dest(i)
		o := natpredict.Observation{
			Time: base.Add(now), LocalPort: localPort, Dest: dst, ExtIP: extIP, ExtPort: nat.Map(localPort, dst),
		}
		_ = pred.Observe(ctx, dcutr.TCP, o)
		for _, m := range methods {
			m.Update(o)
		}
	}
	gap(sc.Delay)
	truth := nat.Map(localPort, punchDest)
	q := natpredict.Observation{Time: base.Add(now), LocalPort: localPort, Dest: punchDest}

	f := pred.Prognosis(dcutr.TCP, q.Time, localPort, Depth)
	t := trial{class: f.Class, methodRanks: make([]int, len(methods))}
	t.rank = rank(f.Candidates, truth)
	for j, m := range methods {
		t.methodRanks[j] = rank(m.Candidates(q, Depth), truth)
	}
	return t
}

func rank(cands []natpredict.Candidate, truth int) int {
	for j, c := range cands {
		if c.Port == truth {
			return j + 1
		}
	}
	return 0
}

// foreign allocates a Poisson number of mappings for other hosts.
func foreign(nat *SimNAT, r *rand.Rand, mean float64) {
	if mean <= 0 {
		return
	}
	if mean > 100 {
		// the product method underflows: the normal approximation
		for range max(int(math.Round(mean+math.Sqrt(mean)*r.NormFloat64())), 0) {
			nat.Foreign()
		}
		return
	}
	l, k, p := math.Exp(-mean), 0, 1.0
	for {
		p *= r.Float64()
		if p <= l {
			break
		}
		k++
	}
	for range k {
		nat.Foreign()
	}
}

func expectedClass(sc Scenario) []natpredict.Class {
	switch sc.Policy {
	case PolicyPreserving:
		return []natpredict.Class{natpredict.ClassPreserving}
	case PolicySequential, PolicyJump:
		return []natpredict.Class{natpredict.ClassSequential}
	case PolicyParity:
		return []natpredict.Class{natpredict.ClassParity}
	case PolicyPerDestination:
		if sc.Dst == DstSingle {
			// one destination host: indistinguishable from a quiet shared counter
			return []natpredict.Class{natpredict.ClassPerDestination, natpredict.ClassSequential}
		}
		return []natpredict.Class{natpredict.ClassPerDestination}
	case PolicyBlock:
		return []natpredict.Class{natpredict.ClassBlock}
	default:
		return []natpredict.Class{natpredict.ClassRandom}
	}
}

func count(c *[3]int, rank int) {
	for i, k := range []int{1, 8, Depth} {
		if rank >= 1 && rank <= k {
			c[i]++
		}
	}
}

func rates(c [3]int, trials float64) Rates {
	return Rates{Top1: float64(c[0]) / trials, Top8: float64(c[1]) / trials, Top64: float64(c[2]) / trials}
}

// WriteTable prints results as a Markdown table: the mixture, then top-8 of
// every method on its own.
func WriteTable(w io.Writer, rs []Result) error {
	names := MethodNames()
	head := "| policy | noise/s | interval | dst | top-1 | top-8 | top-64 | rank | class | packets |"
	sep := "|---|---|---|---|---|---|---|---|---|---|"
	for _, n := range names {
		head += " " + n + " top-8 |"
		sep += "---|"
	}
	if _, err := fmt.Fprintln(w, head+"\n"+sep); err != nil {
		return err
	}
	for _, r := range rs {
		var b strings.Builder
		fmt.Fprintf(&b, "| %s | %g | %s | %s | %s | %s | %s | %.1f | %s | %.1f |",
			r.Policy, r.Noise, r.Interval, r.Dst,
			pct(r.Mixture.Top1), pct(r.Mixture.Top8), pct(r.Mixture.Top64), r.MeanRank, pct(r.ClassAcc), r.Packets)
		for _, n := range names {
			fmt.Fprintf(&b, " %s |", pct(r.Method(n).Top8))
		}
		if _, err := fmt.Fprintln(w, b.String()); err != nil {
			return err
		}
	}
	return nil
}

func pct(v float64) string {
	return fmt.Sprintf("%.1f%%", 100*v)
}
