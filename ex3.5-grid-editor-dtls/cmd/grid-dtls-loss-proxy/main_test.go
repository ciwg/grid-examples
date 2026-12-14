package main

import (
	"net"
	"testing"
	"time"
)

func TestLossProxyDropsInitialClientDatagramAndForwardsRetry(t *testing.T) {
	upstream, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("listen upstream: %v", err)
	}
	defer func() {
		if closeErr := upstream.Close(); closeErr != nil {
			t.Errorf("close upstream: %v", closeErr)
		}
	}()
	go func() {
		buffer := make([]byte, 64)
		for {
			count, address, readErr := upstream.ReadFromUDP(buffer)
			if readErr != nil {
				return
			}
			if _, writeErr := upstream.WriteToUDP(buffer[:count], address); writeErr != nil {
				return
			}
		}
	}()

	proxy, err := newLossProxy(lossProxyConfig{ListenEndpoint: "127.0.0.1:0", UpstreamEndpoint: upstream.LocalAddr().String(), DropFirst: 1})
	if err != nil {
		t.Fatalf("new loss proxy: %v", err)
	}
	defer func() {
		if closeErr := proxy.Close(); closeErr != nil {
			t.Errorf("close proxy: %v", closeErr)
		}
	}()
	go func() {
		_ = proxy.Serve()
	}()

	client, err := net.DialUDP("udp", nil, proxy.listener.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	defer func() {
		if closeErr := client.Close(); closeErr != nil {
			t.Errorf("close client: %v", closeErr)
		}
	}()
	if _, err := client.Write([]byte("first")); err != nil {
		t.Fatalf("write dropped packet: %v", err)
	}
	if err := client.SetReadDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
		t.Fatalf("set drop deadline: %v", err)
	}
	buffer := make([]byte, 64)
	if _, err := client.Read(buffer); err == nil {
		t.Fatal("first packet was not dropped")
	}
	if _, err := client.Write([]byte("retry")); err != nil {
		t.Fatalf("write retry packet: %v", err)
	}
	if err := client.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("set retry deadline: %v", err)
	}
	count, err := client.Read(buffer)
	if err != nil {
		t.Fatalf("read forwarded retry: %v", err)
	}
	if got := string(buffer[:count]); got != "retry" {
		t.Fatalf("forwarded reply = %q, want retry", got)
	}
}

func TestLossProxyConfigRequiresEndpoints(t *testing.T) {
	if err := (lossProxyConfig{}).validate(); err == nil {
		t.Fatal("empty loss proxy config was accepted")
	}
	if err := (lossProxyConfig{ListenEndpoint: "127.0.0.1:0", UpstreamEndpoint: "127.0.0.1:9", DropFirst: -1}).validate(); err == nil {
		t.Fatal("negative drop-first was accepted")
	}
}

func TestLossProxyDuplicatesFirstForwardedDatagram(t *testing.T) {
	upstream, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("listen upstream: %v", err)
	}
	defer func() {
		if closeErr := upstream.Close(); closeErr != nil {
			t.Errorf("close upstream: %v", closeErr)
		}
	}()
	received := make(chan string, 2)
	go func() {
		buffer := make([]byte, 64)
		for {
			count, _, readErr := upstream.ReadFromUDP(buffer)
			if readErr != nil {
				return
			}
			received <- string(buffer[:count])
		}
	}()

	proxy, err := newLossProxy(lossProxyConfig{ListenEndpoint: "127.0.0.1:0", UpstreamEndpoint: upstream.LocalAddr().String(), DuplicateFirstForwarded: true})
	if err != nil {
		t.Fatalf("new loss proxy: %v", err)
	}
	defer func() {
		if closeErr := proxy.Close(); closeErr != nil {
			t.Errorf("close proxy: %v", closeErr)
		}
	}()
	go func() {
		_ = proxy.Serve()
	}()
	client, err := net.DialUDP("udp", nil, proxy.listener.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	defer func() {
		if closeErr := client.Close(); closeErr != nil {
			t.Errorf("close client: %v", closeErr)
		}
	}()
	if _, err := client.Write([]byte("duplicate-me")); err != nil {
		t.Fatalf("write duplicate packet: %v", err)
	}
	for index := 0; index < 2; index++ {
		select {
		case got := <-received:
			if got != "duplicate-me" {
				t.Fatalf("forwarded datagram = %q, want duplicate-me", got)
			}
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for duplicated datagram")
		}
	}
}
