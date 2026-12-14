package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"time"
)

// DocumentInitialization is the valid Automerge state created for one
// imported source document. The change is submitted through live-document;
// this struct does not create a second document protocol. Source: DI-gofup.
type DocumentInitialization struct {
	ChangeBase64  string `json:"change_base64"`
	ReplicaBase64 string `json:"replica_base64"`
}

// DocumentInitializer creates a canonical, writable Automerge base from UTF-8
// source bytes. Browser and Neovim use the same Automerge format. Source:
// DI-gofup.
type DocumentInitializer interface {
	Initialize([]byte) (DocumentInitialization, error)
}

type nodeDocumentInitializer struct {
	nodeCommand string
	scriptPath  string
}

// NewNodeDocumentInitializer keeps the Automerge implementation in the
// already-shipped Node embodiment instead of inventing a second Go CRDT
// serializer. Source: DI-gofup.
func NewNodeDocumentInitializer(nodeCommand string, scriptPath string) DocumentInitializer {
	if nodeCommand == "" {
		nodeCommand = "node"
	}
	return nodeDocumentInitializer{nodeCommand: nodeCommand, scriptPath: filepath.Clean(scriptPath)}
}

func (initializer nodeDocumentInitializer) Initialize(content []byte) (DocumentInitialization, error) {
	if initializer.scriptPath == "" || initializer.scriptPath == "." {
		return DocumentInitialization{}, fmt.Errorf("document initializer script is required")
	}
	requestBytes, err := json.Marshal(map[string]string{"content_base64": base64.StdEncoding.EncodeToString(content)})
	if err != nil {
		return DocumentInitialization{}, fmt.Errorf("encode document initializer request: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, initializer.nodeCommand, initializer.scriptPath)
	command.Stdin = bytes.NewReader(requestBytes)
	responseBytes, err := command.Output()
	if err != nil {
		return DocumentInitialization{}, fmt.Errorf("run document initializer: %w", err)
	}
	var initialized DocumentInitialization
	if err := json.Unmarshal(responseBytes, &initialized); err != nil {
		return DocumentInitialization{}, fmt.Errorf("decode document initializer response: %w", err)
	}
	if initialized.ChangeBase64 == "" || initialized.ReplicaBase64 == "" {
		return DocumentInitialization{}, fmt.Errorf("document initializer returned incomplete state")
	}
	if _, err := base64.StdEncoding.DecodeString(initialized.ChangeBase64); err != nil {
		return DocumentInitialization{}, fmt.Errorf("document initializer change: %w", err)
	}
	if _, err := base64.StdEncoding.DecodeString(initialized.ReplicaBase64); err != nil {
		return DocumentInitialization{}, fmt.Errorf("document initializer replica: %w", err)
	}
	return initialized, nil
}
