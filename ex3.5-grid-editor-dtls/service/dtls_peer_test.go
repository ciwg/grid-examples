package service_test

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/service"
	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/store"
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
	defer cancelB()
	nodeB, err := appB.StartDTLSPeerDelivery(ctxB, service.DTLSPeerConfig{ListenEndpoint: endpoint})
	if err != nil {
		t.Fatalf("start node b: %v", err)
	}
	waitForSyncCount(t, appB, 1)
	cancelB()
	// Intent: Keep the same endpoint without racing the old listener's
	// asynchronous shutdown. Source: DI-bulur.
	waitForDTLSPeerShutdown(t, nodeB)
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

func waitForDTLSPeerShutdown(t *testing.T, node service.DTLSPeerNode) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := node.WaitForShutdown(ctx); err != nil {
		t.Fatalf("wait for dtls receiver shutdown: %v", err)
	}
}

// Intent: A receipt stall must leave the original envelope retryable while
// later eligible changes still reach the peer. Source: DI-bulur.
func TestDirectDTLSReceiptTimeoutPreservesQueuedEnvelope(t *testing.T) {
	rootA := filepath.Join(t.TempDir(), "node-a")
	appA := newLifecycleApp(t, rootA)
	appB := newLifecycleApp(t, filepath.Join(t.TempDir(), "node-b"))

	command := exec.Command("node", "-e", `
const Automerge = require("@automerge/automerge");
const encode = doc => Buffer.from(Automerge.getLastLocalChange(doc)).toString("base64");
const first = Automerge.change(Automerge.init(), doc => { doc.text = "first"; });
const firstChange = encode(first);
const second = Automerge.change(first, doc => { doc.text += " then second"; });
process.stdout.write(JSON.stringify([firstChange, encode(second)]));
`)
	command.Dir = filepath.Join(repoRoot(t), "web")
	result, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("make fictional Automerge changes: %v: %s", err, result)
	}
	var changes [2]string
	if err := json.Unmarshal(result, &changes); err != nil || changes[0] == "" || changes[1] == "" {
		t.Fatalf("decode Automerge fixture: %v", err)
	}
	first, err := appA.PostSync("demo", "alice", "bob", changes[0], "browser", "", "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := appA.PostSync("demo", "alice", "bob", changes[1], "browser", "", "")
	if err != nil {
		t.Fatal(err)
	}
	independent, err := appA.PostSync("independent", "alice", "bob", changes[0], "browser", "", "")
	if err != nil {
		t.Fatal(err)
	}
	messages, _ := appA.PeerMessagesSince(first.Offset, 1)
	if len(messages) != 1 {
		t.Fatal("fixture did not persist the first envelope")
	}
	firstEnvelope := messages[0]

	identity, _, _, err := transport.NewDTLSIdentity()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := transport.DTLSListen("127.0.0.1:0", identity)
	if err != nil {
		t.Fatal(err)
	}
	serverContext, cancelServer := context.WithCancel(context.Background())
	release := make(chan struct{})
	served := make(chan error, 1)
	deliveries := make(chan string, 32)
	go func() {
		served <- transport.DTLSServe(serverContext, listener, func(payload []byte) ([]byte, error) {
			if err := appB.IngestRawBase64(string(payload)); err != nil {
				return nil, err
			}
			select {
			case deliveries <- string(payload):
			default:
			}
			if string(payload) == firstEnvelope {
				select {
				case <-release:
				case <-serverContext.Done():
					return nil, serverContext.Err()
				}
			}
			return []byte("accepted"), nil
		})
	}()
	t.Cleanup(func() {
		cancelServer()
		select {
		case err := <-served:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("receipt fixture did not shut down")
		}
	})
	config := service.DTLSPeerConfig{ListenEndpoint: "127.0.0.1:0", Peers: []service.DTLSPeerInvite{{
		Endpoint: listener.Addr().String(), CertificateBase64: base64.StdEncoding.EncodeToString(identity.DER),
		CertificateFingerprint: identity.Fingerprint,
	}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	nodeA, err := appA.StartDTLSPeerDelivery(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case delivered := <-deliveries:
		if delivered != firstEnvelope {
			t.Fatal("sender did not attempt the first envelope in order")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("receiver did not accept the first envelope")
	}
	waitForDTLSLedgerState(t, appA, 1, 1)
	cancel()
	waitForDTLSPeerShutdown(t, nodeA)
	// Ignore observations from the stopped sender before verifying the retry.
	for len(deliveries) > 0 {
		<-deliveries
	}
	restarted := newLifecycleApp(t, rootA)
	waitForDTLSLedgerState(t, restarted, 1, 1)
	close(release)
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	nodeA, err = restarted.StartDTLSPeerDelivery(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case retried := <-deliveries:
		if retried != firstEnvelope {
			t.Fatal("restart did not retry the exact retained envelope")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("receiver did not see the retry after restart")
	}
	waitForDTLSLedgerState(t, restarted, 0, 0)
	cancel()
	waitForDTLSPeerShutdown(t, nodeA)
	feed := appB.SyncFeed("demo", 0, 8).Messages
	if len(feed) != 2 || feed[0].EnvelopeCID != first.EnvelopeCID || feed[1].EnvelopeCID != second.EnvelopeCID {
		t.Fatalf("dependent document acceptance order or deduplication differs: %+v", feed)
	}
	other := appB.SyncFeed("independent", 0, 8).Messages
	if len(other) != 1 || other[0].EnvelopeCID != independent.EnvelopeCID {
		t.Fatalf("later independent envelope did not reach the receiver exactly once: %+v", other)
	}
}

func waitForDTLSLedgerState(t *testing.T, app *service.App, pending, failed int) {
	t.Helper()
	deadline := time.Now().Add(24 * time.Second)
	for time.Now().Before(deadline) {
		statuses := app.State("demo").PeerDelivery
		if len(statuses) == 1 && statuses[0].Pending == pending && statuses[0].Failed == failed {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("peer ledger = %+v, want %d pending and %d failed", app.State("demo").PeerDelivery, pending, failed)
}

// Intent: Keep multiple sessions active while stopping and exercise the exact
// same UDP endpoint repeatedly. Source: DI-bulur.
func TestDirectDTLSShutdownWaitsForUDPRelease(t *testing.T) {
	root := t.TempDir()
	config := service.DTLSPeerConfig{ListenEndpoint: "127.0.0.1:0"}
	clientIdentity, _, _, err := transport.NewDTLSIdentity()
	if err != nil {
		t.Fatal(err)
	}
	for range 4 {
		app := newLifecycleApp(t, root)
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		node, err := app.StartDTLSPeerDelivery(ctx, config)
		if err != nil {
			t.Fatalf("start or rebind receiver: %v", err)
		}
		config.ListenEndpoint = node.Endpoint
		for range 2 {
			connection, err := transport.DTLSDial(node.Endpoint, clientIdentity, node.Identity.DER, node.Identity.Fingerprint)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := connection.Close(); err != nil {
					t.Error(err)
				}
			})
			// Send only the length header so the accepted session is in flight.
			if _, err := connection.Write([]byte{0, 0, 0, 8}); err != nil {
				t.Fatal(err)
			}
		}
		wait, stop := context.WithTimeout(context.Background(), 10*time.Millisecond)
		err = node.WaitForShutdown(wait)
		stop()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("wait with active listener = %v, want deadline error", err)
		}
		// Proceed to the replacement only after a later wait succeeds.
		cancel()
		waitForDTLSPeerShutdown(t, node)
	}
	t.Run("deadline during shutdown", func(t *testing.T) {
		app := newLifecycleApp(t, t.TempDir())
		sender := newLifecycleApp(t, t.TempDir())
		record, err := sender.PostSync("shutdown-proof", "alice", "", "AQ==", "browser", "", "")
		if err != nil {
			t.Fatal(err)
		}
		messages, _ := sender.PeerMessagesSince(record.Offset, 1)
		if len(messages) != 1 {
			t.Fatal("fixture did not persist one envelope")
		}

		// Intent: Hold the accepted handler across cancellation so an
		// exhausted wait cannot be mistaken for shutdown completion.
		// Source: DI-bulur.
		entered := make(chan struct{})
		resume := make(chan struct{})
		release := sync.OnceFunc(func() { close(resume) })
		defer release()
		app.SetLiveChangeHooks(func(string) {
			close(entered)
			<-resume
		}, nil)

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		node, err := app.StartDTLSPeerDelivery(ctx, service.DTLSPeerConfig{ListenEndpoint: "127.0.0.1:0"})
		if err != nil {
			t.Fatal(err)
		}
		ctxSend, cancelSend := context.WithCancel(context.Background())
		defer cancelSend()
		result := make(chan error, 1)
		go func() {
			_, err := transport.DTLSSendContext(ctxSend, node.Endpoint, clientIdentity, node.Identity.DER, node.Identity.Fingerprint, []byte(messages[0]))
			result <- err
		}()
		select {
		case <-entered:
		case err := <-result:
			t.Fatalf("exchange ended before the accepted handler entered: %v", err)
		case <-time.After(5 * time.Second):
			t.Fatal("accepted handler did not enter")
		}
		cancel()
		wait, stop := context.WithTimeout(context.Background(), 20*time.Millisecond)
		err = node.WaitForShutdown(wait)
		stop()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("wait during shutdown = %v, want deadline error", err)
		}
		cancelSend()
		select {
		case err := <-result:
			if err == nil {
				t.Fatal("exchange received a receipt from the interrupted handler")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("client did not observe shutdown")
		}
		// Only a subsequent successful wait allows the replacement to bind.
		release()
		waitForDTLSPeerShutdown(t, node)
		accepted := app.SyncFeed("shutdown-proof", 0, 4).Messages
		if len(accepted) != 1 || accepted[0].EnvelopeCID != record.EnvelopeCID {
			t.Fatalf("accepted envelope changed during shutdown: %+v", accepted)
		}
		restartContext, cancelRestart := context.WithCancel(context.Background())
		defer cancelRestart()
		replacement, err := app.StartDTLSPeerDelivery(restartContext, service.DTLSPeerConfig{ListenEndpoint: node.Endpoint})
		if err != nil {
			t.Fatalf("rebind after confirmed shutdown: %v", err)
		}
		cancelRestart()
		waitForDTLSPeerShutdown(t, replacement)
	})
	t.Run("receiver waiting after receipt", func(t *testing.T) {
		root := t.TempDir()
		app := newLifecycleApp(t, root)
		sender := newLifecycleApp(t, t.TempDir())
		record, err := sender.PostSync("receipt-restart", "alice", "", "AQ==", "browser", "", "")
		if err != nil {
			t.Fatal(err)
		}
		messages, _ := sender.PeerMessagesSince(record.Offset, 1)
		if len(messages) != 1 {
			t.Fatal("fixture did not persist the first envelope")
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		node, err := app.StartDTLSPeerDelivery(ctx, service.DTLSPeerConfig{ListenEndpoint: "127.0.0.1:0"})
		if err != nil {
			t.Fatal(err)
		}
		connect := func() (_ net.Conn, headerTimedOut bool, err error) {
			connection, err := transport.DTLSDial(node.Endpoint, clientIdentity, node.Identity.DER, node.Identity.Fingerprint)
			if err != nil {
				return nil, false, err
			}
			defer func() {
				if err != nil {
					err = errors.Join(err, connection.Close())
				}
			}()
			if err := connection.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
				return nil, false, err
			}
			var length [4]byte
			binary.BigEndian.PutUint32(length[:], uint32(len(messages[0])))
			if _, err := connection.Write(length[:]); err != nil {
				return nil, false, err
			}
			if _, err := io.WriteString(connection, messages[0]); err != nil {
				return nil, false, err
			}
			if _, err := io.ReadFull(connection, length[:]); err != nil {
				var timeout net.Error
				return nil, errors.As(err, &timeout) && timeout.Timeout(), err
			}
			var receipt [len("accepted")]byte
			if binary.BigEndian.Uint32(length[:]) != uint32(len(receipt)) {
				return nil, false, fmt.Errorf("unexpected receipt length: %d", binary.BigEndian.Uint32(length[:]))
			}
			if _, err := io.ReadFull(connection, receipt[:]); err != nil || string(receipt[:]) != "accepted" {
				return nil, false, fmt.Errorf("receipt = %q, error = %v", receipt, err)
			}
			return connection, false, nil
		}
		// Intent: Retry only the known pre-receipt fixture deadline. A body
		// failure or any failure after receipt still fails this test on its
		// first attempt. Source: DI-dirav.
		var connection net.Conn
		for attempt := 1; attempt <= 3; attempt++ {
			var headerTimedOut bool
			connection, headerTimedOut, err = connect()
			if err == nil {
				break
			}
			if !headerTimedOut || attempt == 3 {
				t.Fatalf("establish sender waiting after receipt: %v", err)
			}
			t.Logf("setup attempt %d timed out before the receipt header: %v", attempt, err)
		}
		defer func() {
			if err := connection.Close(); err != nil {
				t.Error(err)
			}
		}()

		// Intent: Stop after the complete receipt while the sender remains
		// connected, then require confirmed release before rebind. Source: DI-dirav.
		cancel()
		shutdown, stopShutdown := context.WithTimeout(context.Background(), 750*time.Millisecond)
		err = node.WaitForShutdown(shutdown)
		stopShutdown()
		if err != nil {
			t.Fatalf("shutdown did not interrupt the receiver wait: %v", err)
		}
		reopened := newLifecycleApp(t, root)
		restartContext, cancelRestart := context.WithCancel(context.Background())
		defer cancelRestart()
		replacement, err := reopened.StartDTLSPeerDelivery(restartContext, service.DTLSPeerConfig{ListenEndpoint: node.Endpoint})
		if err != nil {
			t.Fatalf("rebind after confirmed shutdown: %v", err)
		}
		next, err := sender.PostSync("receipt-restart", "alice", "", "Ag==", "browser", "", "")
		if err != nil {
			t.Fatal(err)
		}
		messages, _ = sender.PeerMessagesSince(next.Offset, 1)
		if len(messages) != 1 {
			t.Fatal("fixture did not persist the second envelope")
		}
		response, err := transport.DTLSSend(node.Endpoint, clientIdentity, replacement.Identity.DER, replacement.Identity.Fingerprint, []byte(messages[0]))
		if err != nil || string(response) != "accepted" {
			t.Fatalf("send after restart: receipt=%q error=%v", response, err)
		}
		accepted := reopened.SyncFeed("receipt-restart", 0, 4).Messages
		if len(accepted) != 2 || accepted[0].EnvelopeCID != record.EnvelopeCID || accepted[1].EnvelopeCID != next.EnvelopeCID {
			t.Fatalf("unexpected accepted changes after rebind: %+v", accepted)
		}
		cancelRestart()
		waitForDTLSPeerShutdown(t, replacement)
	})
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

func TestDirectDTLSQueuesNewEnvelopeBetweenAttemptsAndDeliversAfterRestart(t *testing.T) {
	rootA := t.TempDir()
	appA := newLifecycleApp(t, rootA)
	appB := newLifecycleApp(t, t.TempDir())
	for _, change := range []string{"AQ==", "Ag=="} {
		if _, err := appA.PostSync("demo", "alice", "", change, "browser", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	initial, _ := appA.PeerEntriesSince(0, 4)
	if len(initial) != 2 {
		t.Fatalf("fixture needs two initial envelopes, got %d", len(initial))
	}
	identity, _, _, err := transport.NewDTLSIdentity()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := transport.DTLSListen("127.0.0.1:0", identity)
	if err != nil {
		t.Fatal(err)
	}
	peer := service.DTLSPeerInvite{
		Endpoint: listener.Addr().String(), CertificateBase64: base64.StdEncoding.EncodeToString(identity.DER), CertificateFingerprint: identity.Fingerprint,
	}
	ctxReceiver, cancelReceiver := context.WithCancel(context.Background())
	var delivering atomic.Bool
	attempts := make(chan string, 8)
	release := make(chan struct{})
	releaseStalls := sync.OnceFunc(func() { close(release) })
	serveDone := make(chan error, 1)
	go func() {
		serveDone <- transport.DTLSServe(ctxReceiver, listener, func(payload []byte) ([]byte, error) {
			if !delivering.Load() {
				attempts <- string(payload)
				<-release
				return []byte("retry"), nil
			}
			return []byte("accepted"), appB.IngestRawBase64(string(payload))
		})
	}()
	defer func() {
		releaseStalls()
		cancelReceiver()
		if err := <-serveDone; err != nil {
			t.Errorf("close test receiver: %v", err)
		}
	}()
	ctxA, cancelA := context.WithCancel(context.Background())
	defer cancelA()
	nodeA, err := appA.StartDTLSPeerDelivery(ctxA, service.DTLSPeerConfig{ListenEndpoint: "127.0.0.1:0", Peers: []service.DTLSPeerInvite{peer}})
	if err != nil {
		t.Fatal(err)
	}
	waitForAttempt := func(want store.Entry) {
		t.Helper()
		select {
		case payload := <-attempts:
			if payload != want.RawBase64 {
				t.Fatalf("attempted envelope differed from expected CID %s at offset %d", want.EnvelopeCID, want.Offset)
			}
		case <-time.After(8 * time.Second):
			t.Fatalf("did not observe send attempt for CID %s", want.EnvelopeCID)
		}
	}
	waitForAttempt(initial[0])
	accepted, err := appA.PostSync("demo", "alice", "", "Aw==", "browser", "", "")
	if err != nil {
		t.Fatal(err)
	}
	entries, _ := appA.PeerEntriesSince(accepted.Offset, 1)
	if len(entries) != 1 || entries[0].EnvelopeCID != accepted.EnvelopeCID {
		t.Fatal("new edit is missing from the accepted log")
	}
	// Intent: Observe the ledger after the first send's deadline and while the
	// second original entry holds the fixed batch open. Source: DI-hufif.
	waitForAttempt(initial[1])
	ledgerPath := filepath.Join(rootA, "dtls", "peers", identity.Fingerprint+".json")
	contents, err := os.ReadFile(ledgerPath)
	if err != nil {
		t.Fatal(err)
	}
	var ledger struct {
		ScanOffset uint64 `json:"scan_offset"`
		Pending    map[string]struct {
			Entry       store.Entry
			Attempts    uint64
			LastError   string `json:"last_error"`
			LastAttempt string `json:"last_attempt"`
		}
	}
	if err := json.Unmarshal(contents, &ledger); err != nil {
		t.Fatal(err)
	}
	first := ledger.Pending[initial[0].EnvelopeCID]
	newEntry := ledger.Pending[accepted.EnvelopeCID]
	if ledger.ScanOffset != accepted.Offset+1 || newEntry.Entry != entries[0] || newEntry.Attempts != 0 || len(ledger.Pending) != 3 ||
		first.Entry != initial[0] || first.Attempts != 1 || first.LastError == "" || first.LastAttempt == "" {
		t.Fatalf("in-flight pass did not durably admit the exact edit and preserve retry history: cursor=%d pending=%d", ledger.ScanOffset, len(ledger.Pending))
	}
	cancelA()
	waitForDTLSPeerShutdown(t, nodeA)
	select {
	case <-attempts:
		t.Fatal("another envelope entered the fixed send batch before shutdown")
	default:
	}
	retained, err := os.ReadFile(ledgerPath)
	if err != nil || string(retained) != string(contents) {
		t.Fatalf("shutdown changed the persisted pending state: %v", err)
	}

	delivering.Store(true)
	releaseStalls()
	restartedA := newLifecycleApp(t, rootA)
	ctxRestart, cancelRestart := context.WithCancel(context.Background())
	defer cancelRestart()
	restarted, err := restartedA.StartDTLSPeerDelivery(ctxRestart, service.DTLSPeerConfig{ListenEndpoint: "127.0.0.1:0", Peers: []service.DTLSPeerInvite{peer}})
	if err != nil {
		t.Fatal(err)
	}
	// Intent: Observe the restarted sender across existing bounded retries.
	// The wait here does not set or extend any transport deadline. Source: DI-hufif.
	deadline := time.Now().Add(20 * time.Second)
	received := appB.SyncFeed("demo", 0, 16).Messages
	for len(received) < 3 && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
		received = appB.SyncFeed("demo", 0, 16).Messages
	}
	if len(received) != 3 {
		t.Fatalf("restarted receiver accepted %d records, want 3", len(received))
	}
	count := 0
	for _, record := range received {
		if record.EnvelopeCID == accepted.EnvelopeCID && record.MessageBase64 == accepted.MessageBase64 {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("restarted sender delivered %d exact records for CID %s, want one", count, accepted.EnvelopeCID)
	}
	t.Logf("queued CID %s at offset %d with scan cursor %d before the original batch ended; receiver accepted it once after restart", accepted.EnvelopeCID, accepted.Offset, ledger.ScanOffset)
	cancelRestart()
	waitForDTLSPeerShutdown(t, restarted)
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
