// Command grid-dtls-envelope-replay replays one accepted raw envelope through
// a fresh direct-DTLS session for the two-host recovery acceptance proof. It
// is a test tool, not a Grid Editor runtime component. Source: DI-pirov.
package main

import (
	"encoding/base64"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/transport"
)

type replayConfig struct {
	dataRoot               string
	endpoint               string
	certificateBase64      string
	certificateFingerprint string
	rawBase64              string
}

func main() {
	config := replayConfig{}
	flag.StringVar(&config.dataRoot, "data-root", "", "existing local node data root whose DTLS identity will send the replay")
	flag.StringVar(&config.endpoint, "endpoint", "", "direct remote DTLS UDP endpoint")
	flag.StringVar(&config.certificateBase64, "certificate-base64", "", "base64 remote DTLS certificate")
	flag.StringVar(&config.certificateFingerprint, "certificate-fingerprint", "", "pinned remote DTLS certificate fingerprint")
	flag.StringVar(&config.rawBase64, "raw-base64", "", "accepted signed envelope encoded as base64")
	flag.Parse()
	if err := config.validate(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(64)
	}
	if err := config.replay(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("accepted")
}

func (config replayConfig) validate() error {
	if config.dataRoot == "" || config.endpoint == "" || config.certificateBase64 == "" || config.certificateFingerprint == "" || config.rawBase64 == "" {
		return fmt.Errorf("-data-root, -endpoint, -certificate-base64, -certificate-fingerprint, and -raw-base64 are required")
	}
	return nil
}

func (config replayConfig) replay() error {
	peerCertificateDER, err := base64.StdEncoding.DecodeString(config.certificateBase64)
	if err != nil {
		return fmt.Errorf("decode remote certificate: %w", err)
	}
	identity, err := transport.LoadOrCreateDTLSIdentity(
		filepath.Join(config.dataRoot, "dtls", "certificate.pem"),
		filepath.Join(config.dataRoot, "dtls", "private-key.pem"),
	)
	if err != nil {
		return fmt.Errorf("load local dtls identity: %w", err)
	}
	receipt, err := transport.DTLSSend(config.endpoint, identity, peerCertificateDER, config.certificateFingerprint, []byte(config.rawBase64))
	if err != nil {
		return fmt.Errorf("replay direct envelope: %w", err)
	}
	if string(receipt) != "accepted" {
		return fmt.Errorf("replay receipt = %q, want accepted", receipt)
	}
	return nil
}
