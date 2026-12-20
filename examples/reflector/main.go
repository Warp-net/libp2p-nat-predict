// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

// Command reflector uses the library without libp2p: a Prober of your own
// goes into dcutr.New, ProbeNow runs a probe series, Prognosis tells the class
// and the next ports. A lone method from package methods sees the same
// mappings, for comparison.
//
//	go run ./examples/reflector                   reflectors on loopback, no NAT
//	go run ./examples/reflector -serve :3478      a reflector on a host you control
//	go run ./examples/reflector -targets h:3478,h:3479,...
//
// A reflector answers every UDP packet with the address it came from. Every
// target must be another address or port, so that every probe makes a new
// mapping on an endpoint-dependent NAT.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/Warp-net/libp2p-nat-predict"
	"github.com/Warp-net/libp2p-nat-predict/dcutr"
	"github.com/Warp-net/libp2p-nat-predict/methods"
)

const (
	loopbackReflectors = 8
	replyTimeout       = 2 * time.Second
)

func main() {
	var (
		serveAddr = flag.String("serve", "", "run a reflector on this UDP address and stay")
		targets   = flag.String("targets", "", "comma-separated reflectors host:port; loopback ones if empty")
		local     = flag.Int("local", 0, "local UDP port to probe from, 0 for any")
		k         = flag.Int("k", 8, "ports to predict")
	)
	flag.Parse()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	if *serveAddr != "" {
		if err := serve(ctx, *serveAddr); err != nil {
			fail(err)
		}
		return
	}
	dsts := split(*targets)
	if len(dsts) == 0 {
		var err error
		if dsts, err = loopback(ctx, loopbackReflectors); err != nil {
			fail(err)
		}
	}
	if err := run(ctx, dsts, *local, *k); err != nil {
		fail(err)
	}
}

func run(ctx context.Context, dsts []string, local, k int) error {
	s, err := listen(local)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()

	// One method alone sees every answer too, for comparison.
	poisson := methods.NewPoisson(natpredict.DefaultRange, 1)
	prober := &reflectors{socket: s, targets: dsts, method: poisson}

	svc := dcutr.New(ctx, dcutr.Config{}, prober)
	defer svc.Close()
	sent, answered, err := svc.ProbeNow(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("probed %d reflectors from local port %d, %d answered\n", sent, s.LocalPort(), answered)

	now := time.Now()
	f := svc.Prognosis(dcutr.UDP, now, s.LocalPort(), k)
	fmt.Printf("external %s, class %s (weight %.2f), %d mappings\n", f.ExtIP, f.Class, f.Confidence, f.Observations)
	fmt.Printf("next port, all methods (covers %.0f%%): %s\n", 100*f.Coverage, ports(f.Candidates))

	q := natpredict.Observation{Time: now, LocalPort: s.LocalPort()}
	fmt.Printf("next port, Poisson alone:            %s\n", ports(poisson.Candidates(q, k)))
	if !f.Class.Symmetric() {
		fmt.Println("the NAT is not symmetric: the address peers observe works as it is")
	}
	return nil
}

// reflectors is the dcutr.Prober: the socket probes the reflectors in turn,
// and every answer also goes to the lone method.
type reflectors struct {
	socket  *socket
	targets []string
	method  natpredict.Method
}

func (r *reflectors) ProbeTargets(context.Context, int) ([]string, error) {
	return r.targets, nil
}

func (r *reflectors) Probe(ctx context.Context, dst string) (natpredict.Observation, error) {
	o, err := r.socket.Probe(ctx, dst)
	if err == nil {
		r.method.Update(o)
	}
	return o, err
}

// socket is a natpredict.Socket that asks a reflector for its mapping.
type socket struct {
	conn *net.UDPConn
}

func listen(port int) (*socket, error) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{Port: port})
	if err != nil {
		return nil, err
	}
	return &socket{conn: conn}, nil
}

func (s *socket) LocalPort() int { return s.conn.LocalAddr().(*net.UDPAddr).Port } //nolint:forcetypeassert // a UDPConn
func (s *socket) Close() error   { return s.conn.Close() }

func (s *socket) Probe(ctx context.Context, dst string) (natpredict.Observation, error) {
	addr, err := net.ResolveUDPAddr("udp4", dst)
	if err != nil {
		return natpredict.Observation{}, err
	}
	to := addr.AddrPort()
	sent := time.Now()
	if _, err := s.conn.WriteToUDPAddrPort([]byte("natpredict?"), to); err != nil {
		return natpredict.Observation{}, err
	}
	deadline := sent.Add(replyTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = s.conn.SetReadDeadline(deadline)
	buf := make([]byte, 64)
	for {
		n, from, err := s.conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			return natpredict.Observation{}, err
		}
		if from.Port() != to.Port() || from.Addr().Unmap() != to.Addr().Unmap() {
			continue // a late answer to an earlier probe
		}
		ext, err := netip.ParseAddrPort(string(buf[:n]))
		if err != nil {
			return natpredict.Observation{}, err
		}
		return natpredict.Observation{
			Time: sent, LocalPort: s.LocalPort(), Dest: dst, ExtIP: ext.Addr().Unmap(), ExtPort: int(ext.Port()),
		}, nil
	}
}

// serve answers every packet with the address it came from.
func serve(ctx context.Context, addr string) error {
	conn, err := (&net.ListenConfig{}).ListenPacket(ctx, "udp4", addr)
	if err != nil {
		return err
	}
	fmt.Println("reflecting on", conn.LocalAddr())
	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()
	buf := make([]byte, 64)
	for {
		_, from, err := conn.ReadFrom(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		_, _ = conn.WriteTo([]byte(from.String()), from)
	}
}

// loopback starts n reflectors on 127.0.0.1 and returns their addresses.
func loopback(ctx context.Context, n int) ([]string, error) {
	addrs := make([]string, 0, n)
	for range n {
		conn, err := (&net.ListenConfig{}).ListenPacket(ctx, "udp4", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		addrs = append(addrs, conn.LocalAddr().String())
		go func() {
			<-ctx.Done()
			_ = conn.Close()
		}()
		go func() {
			buf := make([]byte, 64)
			for {
				_, from, err := conn.ReadFrom(buf)
				if err != nil {
					return
				}
				_, _ = conn.WriteTo([]byte(from.String()), from)
			}
		}()
	}
	return addrs, nil
}

func ports(cands []natpredict.Candidate) string {
	parts := make([]string, 0, len(cands))
	for _, c := range cands {
		parts = append(parts, fmt.Sprintf("%d (%.2f)", c.Port, c.Score))
	}
	return strings.Join(parts, ", ")
}

func split(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
