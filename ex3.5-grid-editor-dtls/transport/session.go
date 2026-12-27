package transport

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"sync"
	"time"
)

const maxDTLSMessageBytes = 1 << 20
const dtlsExchangeTimeout = 5 * time.Second
const dtlsReceiverCloseWait = time.Second

// DTLSMessageHandler consumes one complete direct-peer message and returns a
// receipt. Intent: Make direct document delivery observable and acknowledgeable
// without assigning durable message meaning to the DTLS transport. Source:
// DI-higom; DI-pirov.
type DTLSMessageHandler func([]byte) ([]byte, error)

// DTLSServe accepts direct peer sessions until the context is cancelled.
// Intent: Return after listener and accepted-session shutdown so the peer can
// verify socket release before rebinding. Source: DI-bulur.
func DTLSServe(ctx context.Context, listener net.Listener, handler DTLSMessageHandler) error {
	serveContext, cancel := context.WithCancel(ctx)
	var listenerErr error
	listenerClosed := make(chan struct{})
	context.AfterFunc(serveContext, func() {
		listenerErr = listener.Close()
		close(listenerClosed)
	})
	var sessions sync.WaitGroup
	var closeMu sync.Mutex
	var closeErr error
	var acceptErr error
	for {
		connection, err := listener.Accept()
		if err != nil {
			if serveContext.Err() == nil {
				acceptErr = fmt.Errorf("accept dtls peer: %w", err)
			}
			break
		}
		log.Printf("grid dtls peer accepted connection from %s", connection.RemoteAddr())
		sessions.Add(1)
		go func() {
			defer sessions.Done()
			if err := serveDTLSSession(serveContext, listenerClosed, connection, handler); err != nil {
				if serveContext.Err() == nil {
					log.Printf("grid dtls peer close session: %v", err)
					return
				}
				closeMu.Lock()
				closeErr = errors.Join(closeErr, err)
				closeMu.Unlock()
			}
		}()
	}
	cancel()
	<-listenerClosed
	sessions.Wait()
	return errors.Join(acceptErr, listenerErr, closeErr)
}

func serveDTLSSession(ctx context.Context, listenerClosed <-chan struct{}, connection net.Conn, handler DTLSMessageHandler) error {
	// Intent: The pinned listener can retain its UDP socket while accepted
	// sessions live. On shutdown, close admission first so the final session
	// close waits for underlying socket release. Source: DI-bulur.
	var closeOnce sync.Once
	var closeErr error
	closeConnection := func() {
		closeOnce.Do(func() { closeErr = connection.Close() })
	}
	stop := context.AfterFunc(ctx, func() {
		<-listenerClosed
		closeConnection()
	})
	if ctx.Err() == nil && handleDTLSConnection(connection, handler) {
		waitForDTLSSenderClose(ctx, connection)
	}
	if !stop() || ctx.Err() != nil {
		<-listenerClosed
	}
	closeConnection()
	return closeErr
}

// DTLSSend delivers one framed message to a known direct peer and returns the
// peer's receipt. Callers retain the message for bounded retry on failure.
func DTLSSend(endpoint string, identity DTLSIdentity, peerCertificateDER []byte, peerFingerprint string, payload []byte) ([]byte, error) {
	return DTLSSendContext(context.Background(), endpoint, identity, peerCertificateDER, peerFingerprint, payload)
}

// DTLSSendContext delivers one framed message and reads its complete receipt.
// Intent: Bound the entire post-handshake exchange so a stalled write or
// receipt cannot hold the serial delivery worker indefinitely. Source: DI-bulur.
func DTLSSendContext(ctx context.Context, endpoint string, identity DTLSIdentity, peerCertificateDER []byte, peerFingerprint string, payload []byte) ([]byte, error) {
	connection, err := dtlsDialContext(ctx, endpoint, identity, peerCertificateDER, peerFingerprint)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := connection.Close(); err != nil {
			log.Printf("grid dtls peer close exchange: %v", err)
		}
	}()
	return exchangeDTLSFrames(ctx, connection, payload)
}

// Intent: Apply one deadline to the frame write and the complete receipt
// read on the established connection. Source: DI-bulur.
func exchangeDTLSFrames(ctx context.Context, connection net.Conn, payload []byte) ([]byte, error) {
	exchangeContext, cancel := context.WithTimeout(ctx, dtlsExchangeTimeout)
	defer cancel()
	deadline, _ := exchangeContext.Deadline()
	if err := connection.SetDeadline(deadline); err != nil {
		return nil, fmt.Errorf("set direct peer exchange deadline: %w", err)
	}
	stop := context.AfterFunc(exchangeContext, func() {
		if err := connection.SetDeadline(time.Now()); err != nil {
			log.Printf("grid dtls peer interrupt exchange: %v", err)
		}
	})
	defer stop()
	if err := writeDTLSFrame(connection, payload); err != nil {
		return nil, fmt.Errorf("write direct peer message: %w", errors.Join(exchangeContext.Err(), err))
	}
	receipt, err := readDTLSFrame(connection)
	if err != nil {
		return nil, fmt.Errorf("read direct peer receipt: %w", errors.Join(exchangeContext.Err(), err))
	}
	return receipt, nil
}

func handleDTLSConnection(connection net.Conn, handler DTLSMessageHandler) bool {
	payload, err := readDTLSFrame(connection)
	if err != nil {
		log.Printf("grid dtls peer receive frame: %v", err)
		return false
	}
	receipt, err := handler(payload)
	if err != nil {
		receipt = []byte("error: " + err.Error())
	}
	if err := writeDTLSFrame(connection, receipt); err != nil {
		log.Printf("grid dtls peer write receipt: %v", err)
		return false
	}
	return true
}

// Intent: Give the sender a chance to drain the complete receipt before the
// receiver closes. A silent sender cannot hold the session beyond this
// deadline, and the existing shutdown callback interrupts the read on
// cancellation. Source: DI-dirav.
func waitForDTLSSenderClose(ctx context.Context, connection net.Conn) {
	if ctx.Err() != nil {
		return
	}
	if err := connection.SetReadDeadline(time.Now().Add(dtlsReceiverCloseWait)); err != nil {
		log.Printf("grid dtls peer set sender close deadline: %v", err)
		return
	}
	var extra [1]byte
	n, err := connection.Read(extra[:])
	if ctx.Err() != nil || errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
		return
	}
	if err != nil {
		var netErr net.Error
		if !errors.As(err, &netErr) || !netErr.Timeout() {
			log.Printf("grid dtls peer wait for sender close: %v", err)
		}
		return
	}
	log.Printf("grid dtls peer unexpected data after receipt: %d bytes", n)
}

func writeDTLSFrame(writer io.Writer, payload []byte) error {
	if len(payload) == 0 || len(payload) > maxDTLSMessageBytes {
		return fmt.Errorf("dtls frame size %d is outside 1..%d", len(payload), maxDTLSMessageBytes)
	}
	var length [4]byte
	binary.BigEndian.PutUint32(length[:], uint32(len(payload)))
	if _, err := writer.Write(length[:]); err != nil {
		return err
	}
	_, err := writer.Write(payload)
	return err
}

func readDTLSFrame(reader io.Reader) ([]byte, error) {
	var length [4]byte
	if _, err := io.ReadFull(reader, length[:]); err != nil {
		return nil, err
	}
	size := binary.BigEndian.Uint32(length[:])
	if size == 0 || size > maxDTLSMessageBytes {
		return nil, fmt.Errorf("invalid dtls frame size %d", size)
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(reader, payload); err != nil {
		return nil, err
	}
	return payload, nil
}
