// Copyright 2026 Vadim Filin
// SPDX-License-Identifier: AGPL-3.0-or-later

// Command libp2p shows natpredict in a go-libp2p host: identify feeds the TCP
// model, its prognosis goes into every DCUtR CONNECT, and the prognosis is
// printed every minute and on exit. Dial a few peers with -connect to give
// identify something to report. Pass a Sampler to dcutr.New (a socket that
// reports the mapping it got, such as a DHT ping reply) to learn the
// allocator class actively as well; see examples/reflector for one.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/Warp-net/libp2p-nat-predict/dcutr"
	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/protocol/holepunch"
)

func main() {
	port := flag.Int("port", 4001, "TCP port to listen and dial from")
	connect := flag.String("connect", "", "comma-separated multiaddrs with /p2p/ of peers to dial")
	flag.Parse()
	listenPort := *port

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	svc := dcutr.New(ctx, dcutr.Config{ListenPort: listenPort}, nil)
	defer svc.Close()

	h, err := libp2p.New(
		libp2p.ListenAddrStrings(fmt.Sprintf("/ip4/0.0.0.0/tcp/%d", listenPort)),
		libp2p.EnableRelay(),
		libp2p.EnableHolePunching(
			holepunch.WithAddrFilter(svc.AddrFilter()),
			holepunch.WithTracer(svc.Tracer(nil)),
		),
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer func() { _ = h.Close() }()
	if err := svc.Run(h); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("peer", h.ID(), "listening on", h.Addrs())
	// every outbound connection from the listen port is one TCP mapping
	for _, a := range strings.Split(*connect, ",") {
		if a = strings.TrimSpace(a); a == "" {
			continue
		}
		info, err := peer.AddrInfoFromString(a)
		if err == nil {
			err = h.Connect(ctx, *info)
		}
		fmt.Println("connect", a, err)
	}

	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			printPrognosis(svc, listenPort)
			fmt.Println(svc.Metrics())
			return
		case <-ticker.C:
			printPrognosis(svc, listenPort)
		}
	}
}

// printPrognosis shows what the next CONNECT would carry.
func printPrognosis(svc dcutr.Service, listenPort int) {
	f := svc.Prognosis(dcutr.TCP, time.Now(), listenPort, 8)
	if f.Observations == 0 {
		fmt.Println("no outbound connection observed yet")
		return
	}
	fmt.Printf("TCP: %s (weight %.2f) after %d mappings, external %s\n", f.Class, f.Confidence, f.Observations, f.ExtIP)
	for _, c := range f.Candidates {
		fmt.Printf("  %d  %.3f\n", c.Port, c.Score)
	}
}
