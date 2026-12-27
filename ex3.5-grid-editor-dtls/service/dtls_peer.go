package service

import (
	"context"
	"encoding/base64"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/transport"
)

const dtlsPeerDeliveryInterval = 250 * time.Millisecond

// DTLSPeerInvite is the out-of-band material a node needs to establish a
// direct, fingerprint-pinned DTLS connection to another Grid Editor node.
type DTLSPeerInvite struct {
	Endpoint               string
	CertificateBase64      string
	CertificateFingerprint string
}

// DTLSPeerConfig configures one decentralized node's direct DTLS listener and
// known peers.
type DTLSPeerConfig struct {
	ListenEndpoint string
	Peers          []DTLSPeerInvite
}

// DTLSPeerNode describes the running node listener and its invitation identity.
type DTLSPeerNode struct {
	Identity transport.DTLSIdentity
	Endpoint string
	shutdown *dtlsPeerShutdown
}

type dtlsPeerShutdown struct {
	shutdownDone chan struct{}
	err          error
}

// WaitForShutdown reports the result of stopping the node. A caller may wait
// again after its own deadline. Intent: Require confirmed shutdown before
// starting a replacement on this endpoint. Source: DI-bulur.
func (node DTLSPeerNode) WaitForShutdown(ctx context.Context) error {
	if node.shutdown == nil {
		return fmt.Errorf("dtls peer node has no shutdown state")
	}
	select {
	case <-node.shutdown.shutdownDone:
		return node.shutdown.err
	default:
	}
	select {
	case <-node.shutdown.shutdownDone:
		return node.shutdown.err
	case <-ctx.Done():
		return fmt.Errorf("wait for dtls peer shutdown: %w", ctx.Err())
	}
}

// StartDTLSPeerDelivery starts direct peer ingress and durable outbound retry.
// Intent: Keep every node responsible for its own signed-envelope persistence
// and direct peer delivery rather than delegating live collaboration to a
// central relay. Source: DI-higom; DI-pirov.
func (app *App) StartDTLSPeerDelivery(ctx context.Context, peerConfig DTLSPeerConfig) (DTLSPeerNode, error) {
	if peerConfig.ListenEndpoint == "" {
		return DTLSPeerNode{}, fmt.Errorf("dtls listener endpoint is required")
	}
	identity, err := transport.LoadOrCreateDTLSIdentity(
		filepath.Join(app.dataRoot, "dtls", "certificate.pem"),
		filepath.Join(app.dataRoot, "dtls", "private-key.pem"),
	)
	if err != nil {
		return DTLSPeerNode{}, fmt.Errorf("load dtls node identity: %w", err)
	}
	listener, err := transport.DTLSListen(peerConfig.ListenEndpoint, identity)
	if err != nil {
		return DTLSPeerNode{}, err
	}
	endpoint := listener.Addr().String()
	peerContext, cancelPeers := context.WithCancel(ctx)
	shutdown := &dtlsPeerShutdown{shutdownDone: make(chan struct{})}
	var workers sync.WaitGroup
	for _, peerInvite := range peerConfig.Peers {
		workers.Add(1)
		go func() {
			defer workers.Done()
			app.deliverDTLSPeer(peerContext, identity, peerInvite)
		}()
	}
	// Intent: Publish a shutdown result only after accepted sessions release
	// the listener and outbound workers finish their final ledger handling.
	// Source: DI-bulur.
	go func() {
		serveErr := transport.DTLSServe(peerContext, listener, func(payload []byte) ([]byte, error) {
			if err := app.IngestRawBase64(string(payload)); err != nil {
				return nil, err
			}
			return []byte("accepted"), nil
		})
		if serveErr != nil {
			log.Printf("grid dtls peer serve: %v", serveErr)
		}
		cancelPeers()
		workers.Wait()
		shutdown.err = serveErr
		close(shutdown.shutdownDone)
	}()
	return DTLSPeerNode{Identity: identity, Endpoint: endpoint, shutdown: shutdown}, nil
}

func (app *App) deliverDTLSPeer(ctx context.Context, identity transport.DTLSIdentity, peerInvite DTLSPeerInvite) {
	peerCertificateDER, err := base64.StdEncoding.DecodeString(peerInvite.CertificateBase64)
	if err != nil {
		log.Printf("grid dtls peer invitation decode: %v", err)
		return
	}
	ledger, err := openDTLSDeliveryLedger(filepath.Join(app.dataRoot, "dtls", "peers", peerLedgerName(peerInvite.CertificateFingerprint)))
	if err != nil {
		log.Printf("grid dtls peer delivery ledger: %v", err)
		return
	}
	deliveryTicker := time.NewTicker(dtlsPeerDeliveryInterval)
	defer deliveryTicker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		app.scanPeerDeliveryQueue(ctx, ledger, peerInvite.Endpoint)
		// Intent: Keep this pass fixed when a rescan admits new work. Only
		// the next pass may schedule that work. Source: DI-hufif.
		batch := ledger.pending()
		for _, pending := range batch {
			if ctx.Err() != nil {
				return
			}
			// Intent: Bound each attempt while keeping the original envelope
			// available to the existing serial retry pass. Source: DI-bulur.
			receipt, sendErr := transport.DTLSSendContext(ctx, peerInvite.Endpoint, identity, peerCertificateDER, peerInvite.CertificateFingerprint, []byte(pending.Entry.RawBase64))
			if ctx.Err() != nil {
				// Shutdown leaves this already-durable entry for the next worker
				// instead of starting a new ledger write during cancellation.
				return
			}
			if sendErr != nil || string(receipt) != "accepted" {
				deliveryErr := sendErr
				if deliveryErr == nil {
					deliveryErr = fmt.Errorf("unexpected receipt %q", string(receipt))
				}
				if err := ledger.markFailed(pending.Entry.EnvelopeCID, deliveryErr); err != nil {
					log.Printf("grid dtls peer failure record %s: %v", peerInvite.Endpoint, err)
				}
				if sendErr != nil {
					log.Printf("grid dtls peer delivery to %s: %v", peerInvite.Endpoint, sendErr)
				} else {
					log.Printf("grid dtls peer delivery to %s: receipt %q", peerInvite.Endpoint, string(receipt))
				}
			} else if err := ledger.markDelivered(pending.Entry.EnvelopeCID); err != nil {
				log.Printf("grid dtls peer delivery receipt record %s: %v", peerInvite.Endpoint, err)
			}
			app.scanPeerDeliveryQueue(ctx, ledger, peerInvite.Endpoint)
		}
		select {
		case <-ctx.Done():
			return
		case <-deliveryTicker.C:
		}
	}
}

func (app *App) scanPeerDeliveryQueue(ctx context.Context, ledger *dtlsDeliveryLedger, endpoint string) {
	if ctx.Err() != nil {
		return
	}
	offset := ledger.scanOffset()
	entries, nextOffset := app.peerDeliveryPage(app.log.EntriesSince(offset), offset, defaultFeedLimit)
	if len(entries) == 0 || ctx.Err() != nil {
		return
	}
	if err := ledger.add(entries, nextOffset); err != nil {
		log.Printf("grid dtls peer queue %s: %v", endpoint, err)
	}
}

func peerLedgerName(fingerprint string) string {
	return strings.ToLower(strings.TrimSpace(fingerprint)) + ".json"
}
