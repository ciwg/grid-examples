package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/store"
)

// dtlsDeliveryState is a local, per-peer retry ledger. It is deliberately not
// a Grid envelope: delivery progress is an implementation-local promise that
// lets a node resume transport work after a crash. Source: DI-pirov.
type dtlsDeliveryState struct {
	ScanOffset uint64                       `json:"scan_offset"`
	Pending    map[string]dtlsPendingRecord `json:"pending"`
}

type dtlsPendingRecord struct {
	Entry       store.Entry `json:"entry"`
	Attempts    uint64      `json:"attempts"`
	LastError   string      `json:"last_error"`
	LastAttempt string      `json:"last_attempt"`
}

type dtlsDeliveryLedger struct {
	path  string
	state dtlsDeliveryState
	mu    sync.Mutex
}

type dtlsDeliverySummary struct {
	Pending   int
	Failed    int
	LastError string
}

func openDTLSDeliveryLedger(path string) (*dtlsDeliveryLedger, error) {
	ledger := &dtlsDeliveryLedger{path: path, state: dtlsDeliveryState{Pending: map[string]dtlsPendingRecord{}}}
	bytes, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return ledger, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read peer delivery ledger: %w", err)
	}
	if err := json.Unmarshal(bytes, &ledger.state); err != nil {
		return nil, fmt.Errorf("decode peer delivery ledger: %w", err)
	}
	if ledger.state.Pending == nil {
		ledger.state.Pending = map[string]dtlsPendingRecord{}
	}
	return ledger, nil
}

func (ledger *dtlsDeliveryLedger) scanOffset() uint64 {
	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	return ledger.state.ScanOffset
}

func (ledger *dtlsDeliveryLedger) add(entries []store.Entry, nextOffset uint64) error {
	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	// Intent: Publish the new queue and its cursor only after the same durable
	// replacement commits both. Preserve existing retry records on rescan and
	// leave the previous cursor retryable after a failed write. Source: DI-hufif.
	staged := dtlsDeliveryState{ScanOffset: nextOffset, Pending: maps.Clone(ledger.state.Pending)}
	for _, entry := range entries {
		if _, exists := staged.Pending[entry.EnvelopeCID]; !exists {
			staged.Pending[entry.EnvelopeCID] = dtlsPendingRecord{Entry: entry}
		}
	}
	if err := ledger.saveStateLocked(staged); err != nil {
		return err
	}
	ledger.state = staged
	return nil
}

func (ledger *dtlsDeliveryLedger) pending() []dtlsPendingRecord {
	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	pending := make([]dtlsPendingRecord, 0, len(ledger.state.Pending))
	for _, record := range ledger.state.Pending {
		pending = append(pending, record)
	}
	sort.Slice(pending, func(left, right int) bool { return pending[left].Entry.Offset < pending[right].Entry.Offset })
	return pending
}

func (ledger *dtlsDeliveryLedger) summary() dtlsDeliverySummary {
	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	summary := dtlsDeliverySummary{Pending: len(ledger.state.Pending)}
	for _, pending := range ledger.state.Pending {
		if pending.LastError != "" {
			summary.Failed++
			summary.LastError = pending.LastError
		}
	}
	return summary
}

func (ledger *dtlsDeliveryLedger) markDelivered(envelopeCID string) error {
	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	delete(ledger.state.Pending, envelopeCID)
	return ledger.saveLocked()
}

func (ledger *dtlsDeliveryLedger) markFailed(envelopeCID string, deliveryErr error) error {
	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	record, exists := ledger.state.Pending[envelopeCID]
	if !exists {
		return nil
	}
	record.Attempts++
	record.LastError = deliveryErr.Error()
	record.LastAttempt = time.Now().UTC().Format(time.RFC3339Nano)
	ledger.state.Pending[envelopeCID] = record
	return ledger.saveLocked()
}

func (ledger *dtlsDeliveryLedger) saveLocked() error {
	return ledger.saveStateLocked(ledger.state)
}

func (ledger *dtlsDeliveryLedger) saveStateLocked(state dtlsDeliveryState) error {
	bytes, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode peer delivery ledger: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(ledger.path), 0o700); err != nil {
		return fmt.Errorf("create peer delivery ledger directory: %w", err)
	}
	temporaryPath := ledger.path + ".tmp"
	file, err := os.OpenFile(temporaryPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("open peer delivery staging file: %w", err)
	}
	// Intent: Remove our staging file if a write or replacement fails. The
	// committed ledger remains authoritative in either case. Source: DI-hufif.
	_, writeErr := file.Write(bytes)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return fmt.Errorf("write peer delivery ledger: %w", errors.Join(err, os.Remove(temporaryPath)))
	}
	if err := os.Rename(temporaryPath, ledger.path); err != nil {
		return fmt.Errorf("commit peer delivery ledger: %w", errors.Join(err, os.Remove(temporaryPath)))
	}
	return nil
}
