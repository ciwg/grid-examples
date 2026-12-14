// Command grid-dtls-loss-proxy forwards UDP datagrams while deterministically
// dropping and duplicating deterministic client packets for the real two-host
// direct-DTLS recovery acceptance test. It is a test embodiment tool, never a
// Grid relay. Source: DI-pirov.
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"sync"
)

type lossProxyConfig struct {
	ListenEndpoint          string
	UpstreamEndpoint        string
	DropFirst               int
	DuplicateFirstForwarded bool
}

type lossProxyFlow struct {
	client     *net.UDPAddr
	upstream   *net.UDPConn
	dropped    int
	duplicated bool
}

type lossProxy struct {
	config   lossProxyConfig
	listener *net.UDPConn
	flows    map[string]*lossProxyFlow
	mu       sync.Mutex
}

func main() {
	config := lossProxyConfig{}
	flag.StringVar(&config.ListenEndpoint, "listen", "", "UDP endpoint exposed to the DTLS client")
	flag.StringVar(&config.UpstreamEndpoint, "upstream", "", "real DTLS peer UDP endpoint")
	flag.IntVar(&config.DropFirst, "drop-first", 1, "number of initial client datagrams to drop per flow")
	flag.BoolVar(&config.DuplicateFirstForwarded, "duplicate-first-forwarded", false, "duplicate the first client datagram forwarded per flow")
	flag.Parse()
	if err := config.validate(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(64)
	}
	proxy, err := newLossProxy(config)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer func() {
		if closeErr := proxy.Close(); closeErr != nil {
			fmt.Fprintln(os.Stderr, "close loss proxy:", closeErr)
		}
	}()
	fmt.Printf("loss proxy listening=%s upstream=%s drop_first=%d\n", proxy.listener.LocalAddr(), config.UpstreamEndpoint, config.DropFirst)
	if err := proxy.Serve(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func (config lossProxyConfig) validate() error {
	if config.ListenEndpoint == "" || config.UpstreamEndpoint == "" {
		return fmt.Errorf("-listen and -upstream are required")
	}
	if config.DropFirst < 0 {
		return fmt.Errorf("-drop-first must not be negative")
	}
	return nil
}

func newLossProxy(config lossProxyConfig) (*lossProxy, error) {
	address, err := net.ResolveUDPAddr("udp", config.ListenEndpoint)
	if err != nil {
		return nil, fmt.Errorf("resolve loss proxy listener: %w", err)
	}
	listener, err := net.ListenUDP("udp", address)
	if err != nil {
		return nil, fmt.Errorf("listen loss proxy: %w", err)
	}
	return &lossProxy{config: config, listener: listener, flows: map[string]*lossProxyFlow{}}, nil
}

func (proxy *lossProxy) Serve() error {
	buffer := make([]byte, 64*1024)
	for {
		count, client, err := proxy.listener.ReadFromUDP(buffer)
		if err != nil {
			return fmt.Errorf("read loss proxy datagram: %w", err)
		}
		packet := append([]byte(nil), buffer[:count]...)
		flow, err := proxy.flow(client)
		if err != nil {
			log.Printf("loss proxy flow %s: %v", client, err)
			continue
		}
		if proxy.shouldDrop(flow) {
			log.Printf("loss proxy dropped client datagram from %s", client)
			continue
		}
		if _, err := flow.upstream.Write(packet); err != nil {
			log.Printf("loss proxy forward client datagram: %v", err)
			continue
		}
		if proxy.shouldDuplicate(flow) {
			if _, err := flow.upstream.Write(packet); err != nil {
				log.Printf("loss proxy duplicate client datagram: %v", err)
				continue
			}
			log.Printf("loss proxy duplicated client datagram from %s", client)
		}
	}
}

func (proxy *lossProxy) flow(client *net.UDPAddr) (*lossProxyFlow, error) {
	key := client.String()
	proxy.mu.Lock()
	defer proxy.mu.Unlock()
	if flow := proxy.flows[key]; flow != nil {
		return flow, nil
	}
	upstreamAddress, err := net.ResolveUDPAddr("udp", proxy.config.UpstreamEndpoint)
	if err != nil {
		return nil, fmt.Errorf("resolve loss proxy upstream: %w", err)
	}
	upstream, err := net.DialUDP("udp", nil, upstreamAddress)
	if err != nil {
		return nil, fmt.Errorf("dial loss proxy upstream: %w", err)
	}
	flow := &lossProxyFlow{client: client, upstream: upstream}
	proxy.flows[key] = flow
	go proxy.returnPackets(flow)
	return flow, nil
}

func (proxy *lossProxy) shouldDrop(flow *lossProxyFlow) bool {
	proxy.mu.Lock()
	defer proxy.mu.Unlock()
	if flow.dropped >= proxy.config.DropFirst {
		return false
	}
	flow.dropped++
	return true
}

func (proxy *lossProxy) shouldDuplicate(flow *lossProxyFlow) bool {
	proxy.mu.Lock()
	defer proxy.mu.Unlock()
	if !proxy.config.DuplicateFirstForwarded || flow.duplicated {
		return false
	}
	flow.duplicated = true
	return true
}

func (proxy *lossProxy) returnPackets(flow *lossProxyFlow) {
	buffer := make([]byte, 64*1024)
	for {
		count, err := flow.upstream.Read(buffer)
		if err != nil {
			return
		}
		if _, err := proxy.listener.WriteToUDP(buffer[:count], flow.client); err != nil {
			log.Printf("loss proxy return datagram: %v", err)
			return
		}
	}
}

func (proxy *lossProxy) Close() error {
	proxy.mu.Lock()
	flows := make([]*lossProxyFlow, 0, len(proxy.flows))
	for _, flow := range proxy.flows {
		flows = append(flows, flow)
	}
	proxy.mu.Unlock()
	for _, flow := range flows {
		if err := flow.upstream.Close(); err != nil {
			return fmt.Errorf("close loss proxy upstream: %w", err)
		}
	}
	if err := proxy.listener.Close(); err != nil {
		return fmt.Errorf("close loss proxy listener: %w", err)
	}
	return nil
}
