package transport

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDTLSDialExchangesBytesWithPinnedPeer(t *testing.T) {
	serverIdentity, _, _, err := NewDTLSIdentity()
	if err != nil {
		t.Fatalf("create server identity: %v", err)
	}
	clientIdentity, _, _, err := NewDTLSIdentity()
	if err != nil {
		t.Fatalf("create client identity: %v", err)
	}
	listener, err := DTLSListen("127.0.0.1:0", serverIdentity)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() {
		if closeErr := listener.Close(); closeErr != nil {
			t.Errorf("close listener: %v", closeErr)
		}
	}()

	serverResult := make(chan error, 1)
	go func() {
		connection, acceptErr := listener.Accept()
		if acceptErr != nil {
			serverResult <- acceptErr
			return
		}
		defer func() {
			if closeErr := connection.Close(); closeErr != nil {
				t.Errorf("close server connection: %v", closeErr)
			}
		}()
		payload := make([]byte, len("direct-peer"))
		if _, readErr := io.ReadFull(connection, payload); readErr != nil {
			serverResult <- readErr
			return
		}
		if string(payload) != "direct-peer" {
			serverResult <- io.ErrUnexpectedEOF
			return
		}
		_, writeErr := connection.Write([]byte("ack"))
		serverResult <- writeErr
	}()

	connection, err := DTLSDial(listener.Addr().String(), clientIdentity, serverIdentity.DER, serverIdentity.Fingerprint)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() {
		if closeErr := connection.Close(); closeErr != nil {
			t.Errorf("close client: %v", closeErr)
		}
	}()
	if _, err := connection.Write([]byte("direct-peer")); err != nil {
		t.Fatalf("write: %v", err)
	}
	ack := make([]byte, len("ack"))
	if _, err := io.ReadFull(connection, ack); err != nil {
		t.Fatalf("read ack: %v", err)
	}
	if string(ack) != "ack" {
		t.Fatalf("ack = %q, want ack", ack)
	}
	if err := <-serverResult; err != nil {
		t.Fatalf("server exchange: %v", err)
	}
}

func TestDTLSSendReturnsPeerReceipt(t *testing.T) {
	serverIdentity, _, _, err := NewDTLSIdentity()
	if err != nil {
		t.Fatalf("create server identity: %v", err)
	}
	clientIdentity, _, _, err := NewDTLSIdentity()
	if err != nil {
		t.Fatalf("create client identity: %v", err)
	}
	listener, err := DTLSListen("127.0.0.1:0", serverIdentity)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	serverResult := make(chan error, 1)
	received := make(chan string, 1)
	go func() {
		serverResult <- DTLSServe(ctx, listener, func(payload []byte) ([]byte, error) {
			received <- string(payload)
			return []byte("accepted"), nil
		})
	}()

	receipt, err := DTLSSend(listener.Addr().String(), clientIdentity, serverIdentity.DER, serverIdentity.Fingerprint, []byte("signed-envelope"))
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if string(receipt) != "accepted" {
		t.Fatalf("receipt = %q, want accepted", receipt)
	}
	if payload := <-received; payload != "signed-envelope" {
		t.Fatalf("payload = %q, want signed-envelope", payload)
	}
	cancel()
	if closeErr := listener.Close(); closeErr != nil {
		t.Fatalf("close listener: %v", closeErr)
	}
	if err := <-serverResult; err != nil {
		t.Fatalf("serve: %v", err)
	}
}

// Intent: Observe receipt completion and the receiver close on a real DTLS
// session without scheduling the application reads with sleeps. Source: DI-dirav.
func TestDTLSReceiverWaitsForSenderClose(t *testing.T) {
	sender, receiver := newDTLSReceiverWaitFixture(t, false)
	deadline := receiver.expectWait(t)
	if err := sender.Close(); err != nil {
		t.Fatal(err)
	}
	if closed := receiver.expectClose(t); !closed.Before(deadline) {
		t.Fatal("sender close did not end the wait before the fallback")
	}
}

func TestDTLSReceiverClosesAfterSilentSender(t *testing.T) {
	_, receiver := newDTLSReceiverWaitFixture(t, false)
	deadline := receiver.expectWait(t)
	if closed := receiver.expectClose(t); closed.Before(deadline) {
		t.Fatal("receiver closed while the sender was still open and the deadline had not expired")
	}
}

func TestDTLSReceiverWaitEndsOnCancellation(t *testing.T) {
	_, receiver := newDTLSReceiverWaitFixture(t, false)
	deadline := receiver.expectWait(t)
	receiver.cancel()
	if closed := receiver.expectClose(t); !closed.Before(deadline) {
		t.Fatal("cancellation did not end the wait before the fallback")
	}
}

func TestDTLSReceiverSkipsWaitAfterReceiptWriteFailure(t *testing.T) {
	_, receiver := newDTLSReceiverWaitFixture(t, true)
	receiver.expectClose(t)
	select {
	case <-receiver.writeFailed:
	default:
		t.Fatal("fixture did not fail the receipt body write")
	}
	select {
	case <-receiver.waitDeadline:
		t.Fatal("receiver waited after a failed receipt body write")
	default:
	}
}

type dtlsReceiverWaitFixture struct {
	cancel       context.CancelFunc
	headerRead   chan struct{}
	writeFailed  chan struct{}
	waitDeadline chan dtlsReceiverWaitStart
	closed       chan time.Time
	failBody     bool
}

type dtlsReceiverWaitStart struct {
	started      time.Time
	deadline     time.Time
	writes       int
	bodyComplete bool
}

func (fixture *dtlsReceiverWaitFixture) expectWait(t *testing.T) time.Time {
	t.Helper()
	select {
	case start := <-fixture.waitDeadline:
		if start.writes != 2 || !start.bodyComplete {
			t.Fatal("receiver started waiting before writing the complete receipt")
		}
		if budget := start.deadline.Sub(start.started); budget <= 0 || budget > time.Second {
			t.Fatalf("receiver wait budget = %v, want at most one second", budget)
		}
		return start.deadline
	case <-fixture.closed:
		t.Fatal("receiver closed without waiting after a complete receipt")
	case <-time.After(2 * time.Second):
		t.Fatal("receiver did not start its sender-close wait")
	}
	return time.Time{}
}

func (fixture *dtlsReceiverWaitFixture) expectClose(t *testing.T) time.Time {
	t.Helper()
	select {
	case closed := <-fixture.closed:
		return closed
	case <-time.After(2 * time.Second):
		t.Fatal("receiver did not reach session close")
	}
	return time.Time{}
}

type dtlsReceiverWaitListener struct {
	net.Listener
	fixture *dtlsReceiverWaitFixture
}

func (listener dtlsReceiverWaitListener) Accept() (net.Conn, error) {
	connection, err := listener.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &dtlsReceiverWaitConn{Conn: connection, fixture: listener.fixture}, nil
}

type dtlsReceiverWaitConn struct {
	net.Conn
	fixture      *dtlsReceiverWaitFixture
	reads        int
	writes       int
	bodyComplete bool
}

func (connection *dtlsReceiverWaitConn) Read(data []byte) (int, error) {
	n, err := connection.Conn.Read(data)
	connection.reads++
	if connection.reads == 1 && n == 4 && err == nil {
		close(connection.fixture.headerRead)
	}
	return n, err
}

func (connection *dtlsReceiverWaitConn) Write(data []byte) (int, error) {
	connection.writes++
	if connection.fixture.failBody && connection.writes == 2 {
		close(connection.fixture.writeFailed)
		return 0, io.ErrShortWrite
	}
	n, err := connection.Conn.Write(data)
	if connection.writes == 2 && err == nil && n == len(data) {
		connection.bodyComplete = true
	}
	return n, err
}

func (connection *dtlsReceiverWaitConn) SetReadDeadline(deadline time.Time) error {
	start := dtlsReceiverWaitStart{time.Now(), deadline, connection.writes, connection.bodyComplete}
	if err := connection.Conn.SetReadDeadline(deadline); err != nil {
		return err
	}
	connection.fixture.waitDeadline <- start
	return nil
}

func (connection *dtlsReceiverWaitConn) Close() error {
	connection.fixture.closed <- time.Now()
	return connection.Conn.Close()
}

func newDTLSReceiverWaitFixture(t *testing.T, failBody bool) (net.Conn, *dtlsReceiverWaitFixture) {
	t.Helper()
	serverIdentity, _, _, err := NewDTLSIdentity()
	if err != nil {
		t.Fatal(err)
	}
	clientIdentity, _, _, err := NewDTLSIdentity()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := DTLSListen("127.0.0.1:0", serverIdentity)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	fixture := &dtlsReceiverWaitFixture{
		cancel: cancel, headerRead: make(chan struct{}), writeFailed: make(chan struct{}),
		waitDeadline: make(chan dtlsReceiverWaitStart, 1), closed: make(chan time.Time, 1), failBody: failBody,
	}
	served := make(chan error, 1)
	go func() {
		served <- DTLSServe(ctx, dtlsReceiverWaitListener{Listener: listener, fixture: fixture}, func(payload []byte) ([]byte, error) {
			if string(payload) != "fictional change" {
				return nil, fmt.Errorf("unexpected test payload %q", payload)
			}
			return []byte("accepted"), nil
		})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-served:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(2 * time.Second):
			t.Error("receiver fixture did not complete shutdown")
		}
	})
	sender, err := DTLSDial(listener.Addr().String(), clientIdentity, serverIdentity.DER, serverIdentity.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sender.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := sender.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	const payload = "fictional change"
	if _, err := sender.Write([]byte{0, 0, 0, byte(len(payload))}); err != nil {
		t.Fatal(err)
	}
	// Observe the header at the peer before sending the body so an unrelated
	// early request-body stall cannot satisfy these close-ordering tests.
	select {
	case <-fixture.headerRead:
	case <-time.After(2 * time.Second):
		t.Fatal("receiver did not read the request header")
	}
	if _, err := io.WriteString(sender, payload); err != nil {
		t.Fatal(err)
	}
	receipt, err := readDTLSFrame(sender)
	if failBody {
		if len(receipt) != 0 || !errors.Is(err, io.EOF) {
			t.Fatalf("incomplete receipt = %q, error = %v, want EOF", receipt, err)
		}
	} else if err != nil || string(receipt) != "accepted" {
		t.Fatalf("receipt = %q, error = %v, want accepted", receipt, err)
	}
	return sender, fixture
}

// Intent: Withhold a receipt on a live session so these tests exercise
// a stalled exchange rather than the separate immediate EOF. Source: DI-bulur.
func TestDTLSSendTimesOutWaitingForReceipt(t *testing.T) {
	testDTLSSendWithoutReceipt(t, false)
	t.Run("stalled write", func(t *testing.T) {
		for _, test := range []struct {
			name      string
			interrupt bool
		}{
			{name: "exchange deadline"},
			{name: "caller cancellation", interrupt: true},
		} {
			t.Run(test.name, func(t *testing.T) {
				connection, peer := net.Pipe()
				t.Cleanup(func() {
					if err := errors.Join(connection.Close(), peer.Close()); err != nil {
						t.Error(err)
					}
				})
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				const payload = "fictional change"
				type exchangeResult struct {
					receipt []byte
					err     error
				}
				result := make(chan exchangeResult, 1)
				go func() {
					receipt, err := exchangeDTLSFrames(ctx, connection, []byte(payload))
					result <- exchangeResult{receipt, err}
				}()
				if err := peer.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
					t.Fatal(err)
				}
				// Intent: Read only the header of the synchronous pipe so the
				// payload write must stall before receipt processing. Source: DI-bulur.
				var length [4]byte
				if _, err := io.ReadFull(peer, length[:]); err != nil {
					t.Fatalf("read frame header: %v", err)
				}
				if got := binary.BigEndian.Uint32(length[:]); got != uint32(len(payload)) {
					t.Fatalf("frame size = %d, want %d", got, len(payload))
				}

				wait := dtlsExchangeTimeout + 3*time.Second
				if test.interrupt {
					cancel()
					wait = 2 * time.Second
				}
				select {
				case got := <-result:
					if len(got.receipt) != 0 || !errors.Is(got.err, os.ErrDeadlineExceeded) ||
						!strings.HasPrefix(got.err.Error(), "write direct peer message:") {
						t.Fatalf("stalled write returned receipt %q and error %v, want a write deadline", got.receipt, got.err)
					}
					if test.interrupt && !errors.Is(got.err, context.Canceled) {
						t.Fatalf("stalled write after cancellation returned %v", got.err)
					}
				case <-time.After(wait):
					t.Fatal("payload write remained blocked")
				}
			})
		}
	})
	t.Run("partial receipt", func(t *testing.T) {
		serverIdentity, _, _, err := NewDTLSIdentity()
		if err != nil {
			t.Fatal(err)
		}
		clientIdentity, _, _, err := NewDTLSIdentity()
		if err != nil {
			t.Fatal(err)
		}
		listener, err := DTLSListen("127.0.0.1:0", serverIdentity)
		if err != nil {
			t.Fatal(err)
		}
		partialSent := make(chan struct{})
		release := make(chan struct{})
		peerResult := make(chan error, 1)
		go func() {
			peerResult <- func() (err error) {
				connection, err := listener.Accept()
				if err != nil {
					return err
				}
				defer func() { err = errors.Join(err, connection.Close()) }()
				payload, err := readDTLSFrame(connection)
				if err != nil {
					return err
				}
				if string(payload) != "fictional change" {
					return fmt.Errorf("received %q, want fictional change", payload)
				}
				// Intent: Deliver the receipt header and part of its body, then
				// keep the connection open to test the body read. Source: DI-bulur.
				if _, err := connection.Write([]byte{0, 0, 0, byte(len("accepted"))}); err != nil {
					return err
				}
				if _, err := io.WriteString(connection, "acce"); err != nil {
					return err
				}
				close(partialSent)
				<-release
				return nil
			}()
		}()
		t.Cleanup(func() {
			close(release)
			if err := listener.Close(); err != nil {
				t.Error(err)
			}
			select {
			case err := <-peerResult:
				if err != nil {
					t.Error(err)
				}
			case <-time.After(3 * time.Second):
				t.Error("partial-receipt peer did not shut down")
			}
		})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		type exchangeResult struct {
			receipt []byte
			err     error
		}
		result := make(chan exchangeResult, 1)
		go func() {
			receipt, err := DTLSSendContext(ctx, listener.Addr().String(), clientIdentity, serverIdentity.DER, serverIdentity.Fingerprint, []byte("fictional change"))
			result <- exchangeResult{receipt, err}
		}()
		select {
		case <-partialSent:
		case got := <-result:
			t.Fatalf("exchange ended before peer sent the partial receipt: %v", got.err)
		case <-time.After(dtlsHandshakeTimeout):
			t.Fatal("peer did not send the partial receipt")
		}
		select {
		case got := <-result:
			if len(got.receipt) != 0 || !errors.Is(got.err, context.DeadlineExceeded) {
				t.Fatalf("incomplete receipt = %q, error = %v, want no receipt and a deadline", got.receipt, got.err)
			}
		case <-time.After(dtlsExchangeTimeout + 3*time.Second):
			t.Fatal("incomplete receipt did not time out")
		}
	})
}

func TestDTLSSendCancelsWaitingForReceipt(t *testing.T) {
	testDTLSSendWithoutReceipt(t, true)
}

func testDTLSSendWithoutReceipt(t *testing.T, interrupt bool) {
	t.Helper()
	serverIdentity, _, _, err := NewDTLSIdentity()
	if err != nil {
		t.Fatal(err)
	}
	clientIdentity, _, _, err := NewDTLSIdentity()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := DTLSListen("127.0.0.1:0", serverIdentity)
	if err != nil {
		t.Fatal(err)
	}
	serverContext, cancelServer := context.WithCancel(context.Background())
	received := make(chan string, 1)
	release := make(chan struct{})
	served := make(chan error, 1)
	go func() {
		served <- DTLSServe(serverContext, listener, func(payload []byte) ([]byte, error) {
			received <- string(payload)
			<-release
			return []byte("accepted"), nil
		})
	}()
	t.Cleanup(func() {
		cancelServer()
		close(release)
		select {
		case err := <-served:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(3 * time.Second):
			t.Error("receipt fixture did not shut down")
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := DTLSSendContext(ctx, listener.Addr().String(), clientIdentity, serverIdentity.DER, serverIdentity.Fingerprint, []byte("fictional change"))
		result <- err
	}()
	select {
	case payload := <-received:
		if payload != "fictional change" {
			t.Fatalf("received %q", payload)
		}
	case err := <-result:
		t.Fatalf("exchange ended before peer received the change: %v", err)
	case <-time.After(dtlsHandshakeTimeout):
		t.Fatal("peer did not receive the change")
	}
	want := context.DeadlineExceeded
	wait := dtlsExchangeTimeout + 3*time.Second
	if interrupt {
		cancel()
		want = context.Canceled
		wait = 2 * time.Second
	}
	select {
	case err := <-result:
		if !errors.Is(err, want) {
			t.Fatalf("exchange error = %v, want %v", err, want)
		}
	case <-time.After(wait):
		t.Fatalf("exchange did not return %v", want)
	}
}

func TestLoadOrCreateDTLSIdentityKeepsFingerprint(t *testing.T) {
	certificatePath := filepath.Join(t.TempDir(), "dtls", "certificate.pem")
	privateKeyPath := filepath.Join(filepath.Dir(certificatePath), "private-key.pem")
	first, err := LoadOrCreateDTLSIdentity(certificatePath, privateKeyPath)
	if err != nil {
		t.Fatalf("create identity: %v", err)
	}
	second, err := LoadOrCreateDTLSIdentity(certificatePath, privateKeyPath)
	if err != nil {
		t.Fatalf("reload identity: %v", err)
	}
	if first.Fingerprint != second.Fingerprint {
		t.Fatalf("fingerprint changed: %s != %s", first.Fingerprint, second.Fingerprint)
	}
}

func TestNewDTLSClientConfigRejectsMissingFingerprint(t *testing.T) {
	identity, _, _, err := NewDTLSIdentity()
	if err != nil {
		t.Fatalf("create identity: %v", err)
	}
	if _, err := NewDTLSClientConfig(identity, nil, ""); err == nil {
		t.Fatal("missing fingerprint was accepted")
	}
}
