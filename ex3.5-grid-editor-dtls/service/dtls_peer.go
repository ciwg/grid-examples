package service

import (
	"context"
	"encoding/base64"
	"fmt"
	"log"
	"path/filepath"
	"strings"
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
	go func() {
		<-ctx.Done()
		if closeErr := listener.Close(); closeErr != nil {
			log.Printf("grid dtls listener close: %v", closeErr)
		}
	}()
	go func() {
		serveErr := transport.DTLSServe(ctx, listener, func(payload []byte) ([]byte, error) {
			if err := app.IngestRawBase64(string(payload)); err != nil {
				return nil, err
			}
			return []byte("accepted"), nil
		})
		if serveErr != nil {
			log.Printf("grid dtls peer serve: %v", serveErr)
		}
	}()
	for _, peerInvite := range peerConfig.Peers {
		peerInvite := peerInvite
		go app.deliverDTLSPeer(ctx, identity, peerInvite)
	}
	return DTLSPeerNode{Identity: identity, Endpoint: listener.Addr().String()}, nil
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
		entries, nextOffset := app.PeerEntriesSince(ledger.scanOffset(), defaultFeedLimit)
		if len(entries) > 0 {
			if err := ledger.add(entries, nextOffset); err != nil {
				log.Printf("grid dtls peer queue %s: %v", peerInvite.Endpoint, err)
			}
		}
		for _, pending := range ledger.pending() {
			receipt, sendErr := transport.DTLSSend(peerInvite.Endpoint, identity, peerCertificateDER, peerInvite.CertificateFingerprint, []byte(pending.Entry.RawBase64))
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
				continue
			}
			if err := ledger.markDelivered(pending.Entry.EnvelopeCID); err != nil {
				log.Printf("grid dtls peer delivery receipt record %s: %v", peerInvite.Endpoint, err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-deliveryTicker.C:
		}
	}
}

func peerLedgerName(fingerprint string) string {
	return strings.ToLower(strings.TrimSpace(fingerprint)) + ".json"
}
