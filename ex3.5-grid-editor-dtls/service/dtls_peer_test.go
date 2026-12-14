package service_test

import (
	"context"
	"encoding/base64"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/service"
	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/transport"
)

func TestDirectDTLSPeerReplicationPersistsSignedEnvelope(t *testing.T) {
	appA, err := service.NewApp(filepath.Join(t.TempDir(), "node-a"))
	if err != nil {
		t.Fatalf("new node a: %v", err)
	}
	appB, err := service.NewApp(filepath.Join(t.TempDir(), "node-b"))
	if err != nil {
		t.Fatalf("new node b: %v", err)
	}
	serverIdentity, _, _, err := transport.NewDTLSIdentity()
	if err != nil {
		t.Fatalf("server identity: %v", err)
	}
	clientIdentity, _, _, err := transport.NewDTLSIdentity()
	if err != nil {
		t.Fatalf("client identity: %v", err)
	}
	listener, err := transport.DTLSListen("127.0.0.1:0", serverIdentity)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_ = transport.DTLSServe(ctx, listener, func(payload []byte) ([]byte, error) { return []byte("accepted"), appB.IngestRawBase64(string(payload)) })
	}()
	record, err := appA.PostSync("demo", "alice", "bob", base64.StdEncoding.EncodeToString([]byte{1, 2, 3}), "browser", "", "")
	if err != nil {
		t.Fatalf("post sync: %v", err)
	}
	messages, _ := appA.PeerMessagesSince(record.Offset, 1)
	receipt, err := transport.DTLSSend(listener.Addr().String(), clientIdentity, serverIdentity.DER, serverIdentity.Fingerprint, []byte(messages[0]))
	if err != nil || string(receipt) != "accepted" {
		t.Fatalf("send receipt=%q err=%v", receipt, err)
	}
	feed := appB.SyncFeed("demo", 0, 1)
	if len(feed.Messages) != 1 {
		t.Fatalf("received records = %d, want 1", len(feed.Messages))
	}
	if err := listener.Close(); err != nil {
		t.Fatalf("close listener: %v", err)
	}
}

func TestDirectDTLSRetriesAfterLossAndReceiverRestart(t *testing.T) {
	rootA := filepath.Join(t.TempDir(), "node-a")
	rootB := filepath.Join(t.TempDir(), "node-b")
	appA, err := service.NewApp(rootA)
	if err != nil {
		t.Fatalf("new node a: %v", err)
	}
	peerIdentity, err := transport.LoadOrCreateDTLSIdentity(filepath.Join(rootB, "dtls", "certificate.pem"), filepath.Join(rootB, "dtls", "private-key.pem"))
	if err != nil {
		t.Fatalf("prepare node b identity: %v", err)
	}
	endpoint := freeUDPAddress(t)
	ctxA, cancelA := context.WithCancel(context.Background())
	defer cancelA()
	_, err = appA.StartDTLSPeerDelivery(ctxA, service.DTLSPeerConfig{ListenEndpoint: "127.0.0.1:0", Peers: []service.DTLSPeerInvite{{Endpoint: endpoint, CertificateBase64: base64.StdEncoding.EncodeToString(peerIdentity.DER), CertificateFingerprint: peerIdentity.Fingerprint}}})
	if err != nil {
		t.Fatalf("start node a: %v", err)
	}
	if _, err := appA.PostSync("demo", "alice", "bob", base64.StdEncoding.EncodeToString([]byte{1}), "browser", "", ""); err != nil {
		t.Fatalf("post while peer absent: %v", err)
	}
	appB, err := service.NewApp(rootB)
	if err != nil {
		t.Fatalf("new node b: %v", err)
	}
	ctxB, cancelB := context.WithCancel(context.Background())
	if _, err := appB.StartDTLSPeerDelivery(ctxB, service.DTLSPeerConfig{ListenEndpoint: endpoint}); err != nil {
		t.Fatalf("start node b: %v", err)
	}
	waitForSyncCount(t, appB, 1)
	cancelB()
	if _, err := appA.PostSync("demo", "alice", "bob", base64.StdEncoding.EncodeToString([]byte{2}), "browser", "", ""); err != nil {
		t.Fatalf("post during restart: %v", err)
	}
	appB, err = service.NewApp(rootB)
	if err != nil {
		t.Fatalf("restart node b: %v", err)
	}
	ctxB, cancelB = context.WithCancel(context.Background())
	defer cancelB()
	if _, err := appB.StartDTLSPeerDelivery(ctxB, service.DTLSPeerConfig{ListenEndpoint: endpoint}); err != nil {
		t.Fatalf("restart dtls node b: %v", err)
	}
	waitForSyncCount(t, appB, 2)
}

func TestDirectDTLSPersistentQueueSkipsBlockedEnvelopeAndRetriesAfterRestart(t *testing.T) {
	rootA := filepath.Join(t.TempDir(), "node-a")
	rootB := filepath.Join(t.TempDir(), "node-b")
	appA, err := service.NewApp(rootA)
	if err != nil {
		t.Fatalf("new node a: %v", err)
	}
	appB, err := service.NewApp(rootB)
	if err != nil {
		t.Fatalf("new node b: %v", err)
	}
	if _, err := appA.PostSync("demo", "alice", "bob", base64.StdEncoding.EncodeToString([]byte{1}), "browser", "", ""); err != nil {
		t.Fatalf("post blocked envelope: %v", err)
	}
	if _, err := appA.PostSync("demo", "alice", "bob", base64.StdEncoding.EncodeToString([]byte{2}), "browser", "", ""); err != nil {
		t.Fatalf("post later envelope: %v", err)
	}
	pending, _ := appA.PeerMessagesSince(0, 2)
	if len(pending) != 2 {
		t.Fatalf("queued envelopes = %d, want 2", len(pending))
	}
	blockedEnvelope := pending[0]
	serverIdentity, _, _, err := transport.NewDTLSIdentity()
	if err != nil {
		t.Fatalf("server identity: %v", err)
	}
	listener, err := transport.DTLSListen("127.0.0.1:0", serverIdentity)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() {
		if closeErr := listener.Close(); closeErr != nil {
			t.Errorf("close listener: %v", closeErr)
		}
	}()
	var blockMu sync.Mutex
	blockFirst := true
	ctxServer, cancelServer := context.WithCancel(context.Background())
	defer cancelServer()
	go func() {
		_ = transport.DTLSServe(ctxServer, listener, func(payload []byte) ([]byte, error) {
			blockMu.Lock()
			blocked := blockFirst && string(payload) == blockedEnvelope
			blockMu.Unlock()
			if blocked {
				return []byte("retry"), nil
			}
			return []byte("accepted"), appB.IngestRawBase64(string(payload))
		})
	}()

	peer := service.DTLSPeerInvite{
		Endpoint:               listener.Addr().String(),
		CertificateBase64:      base64.StdEncoding.EncodeToString(serverIdentity.DER),
		CertificateFingerprint: serverIdentity.Fingerprint,
	}
	ctxA, cancelA := context.WithCancel(context.Background())
	if _, err := appA.StartDTLSPeerDelivery(ctxA, service.DTLSPeerConfig{ListenEndpoint: "127.0.0.1:0", Peers: []service.DTLSPeerInvite{peer}}); err != nil {
		t.Fatalf("start node a: %v", err)
	}
	waitForSyncCount(t, appB, 1)
	firstDelivery := appB.SyncFeed("demo", 0, 4).Messages
	if firstDelivery[0].MessageBase64 != base64.StdEncoding.EncodeToString([]byte{2}) {
		t.Fatalf("later envelope did not bypass blocked envelope: %#v", firstDelivery)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		statuses := appA.State("demo").PeerDelivery
		if len(statuses) == 1 && statuses[0].Pending == 1 && statuses[0].Failed == 1 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	statuses := appA.State("demo").PeerDelivery
	if len(statuses) != 1 || statuses[0].Pending != 1 || statuses[0].Failed != 1 || statuses[0].LastError == "" {
		t.Fatalf("blocked peer delivery was not exposed: %#v", statuses)
	}

	// Intent: A sender restart must reload its unresolved per-peer delivery
	// ledger, retry the blocked envelope, and not redeliver the acknowledged
	// later envelope. Source: DI-pirov.
	cancelA()
	blockMu.Lock()
	blockFirst = false
	blockMu.Unlock()
	restartedA, err := service.NewApp(rootA)
	if err != nil {
		t.Fatalf("restart node a: %v", err)
	}
	ctxRestart, cancelRestart := context.WithCancel(context.Background())
	defer cancelRestart()
	if _, err := restartedA.StartDTLSPeerDelivery(ctxRestart, service.DTLSPeerConfig{ListenEndpoint: "127.0.0.1:0", Peers: []service.DTLSPeerInvite{peer}}); err != nil {
		t.Fatalf("start restarted node a: %v", err)
	}
	waitForSyncCount(t, appB, 2)
	allDeliveries := appB.SyncFeed("demo", 0, 4).Messages
	if allDeliveries[0].MessageBase64 != base64.StdEncoding.EncodeToString([]byte{2}) || allDeliveries[1].MessageBase64 != base64.StdEncoding.EncodeToString([]byte{1}) {
		t.Fatalf("delivery order or deduplication mismatch: %#v", allDeliveries)
	}
}

func TestDirectDTLSPersistentQueueSkipsOversizedEnvelope(t *testing.T) {
	rootA := filepath.Join(t.TempDir(), "node-a")
	appA, err := service.NewApp(rootA)
	if err != nil {
		t.Fatalf("new node a: %v", err)
	}
	appB, err := service.NewApp(filepath.Join(t.TempDir(), "node-b"))
	if err != nil {
		t.Fatalf("new node b: %v", err)
	}

	// Intent: A signed envelope that is valid for local storage but too large
	// for one DTLS frame must remain an observable retry failure without
	// preventing a later, deliverable edit from reaching the peer. Source:
	// DI-pirov.
	oversizedChange := make([]byte, 1<<20)
	if _, err := appA.PostSync("demo", "alice", "bob", base64.StdEncoding.EncodeToString(oversizedChange), "browser", "", ""); err != nil {
		t.Fatalf("post oversized envelope: %v", err)
	}
	if _, err := appA.PostSync("demo", "alice", "bob", base64.StdEncoding.EncodeToString([]byte{2}), "browser", "", ""); err != nil {
		t.Fatalf("post later envelope: %v", err)
	}
	pending, _ := appA.PeerMessagesSince(0, 2)
	if len(pending) != 2 || len(pending[0]) <= 1<<20 {
		t.Fatalf("queued oversized envelope was not larger than one DTLS frame: %d entries, first length %d", len(pending), len(pending[0]))
	}

	serverIdentity, _, _, err := transport.NewDTLSIdentity()
	if err != nil {
		t.Fatalf("server identity: %v", err)
	}
	listener, err := transport.DTLSListen("127.0.0.1:0", serverIdentity)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() {
		if closeErr := listener.Close(); closeErr != nil {
			t.Errorf("close listener: %v", closeErr)
		}
	}()
	ctxServer, cancelServer := context.WithCancel(context.Background())
	defer cancelServer()
	go func() {
		_ = transport.DTLSServe(ctxServer, listener, func(payload []byte) ([]byte, error) {
			return []byte("accepted"), appB.IngestRawBase64(string(payload))
		})
	}()

	peer := service.DTLSPeerInvite{
		Endpoint:               listener.Addr().String(),
		CertificateBase64:      base64.StdEncoding.EncodeToString(serverIdentity.DER),
		CertificateFingerprint: serverIdentity.Fingerprint,
	}
	ctxA, cancelA := context.WithCancel(context.Background())
	defer cancelA()
	if _, err := appA.StartDTLSPeerDelivery(ctxA, service.DTLSPeerConfig{ListenEndpoint: "127.0.0.1:0", Peers: []service.DTLSPeerInvite{peer}}); err != nil {
		t.Fatalf("start node a: %v", err)
	}
	waitForSyncCount(t, appB, 1)
	delivered := appB.SyncFeed("demo", 0, 2).Messages
	if len(delivered) != 1 || delivered[0].MessageBase64 != base64.StdEncoding.EncodeToString([]byte{2}) {
		t.Fatalf("later envelope did not bypass oversized envelope: %#v", delivered)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		statuses := appA.State("demo").PeerDelivery
		if len(statuses) == 1 && statuses[0].Pending == 1 && statuses[0].Failed >= 1 && statuses[0].LastError != "" {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("oversized peer delivery was not retained as an exposed failure: %#v", appA.State("demo").PeerDelivery)
}

func freeUDPAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("reserve udp port: %v", err)
	}
	address := listener.LocalAddr().String()
	if err := listener.Close(); err != nil {
		t.Fatalf("release udp port: %v", err)
	}
	return address
}

func waitForSyncCount(t *testing.T, app interface {
	SyncFeed(string, uint64, int) service.SyncFeed
}, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if len(app.SyncFeed("demo", 0, 16).Messages) == want {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d synchronized messages", want)
}
