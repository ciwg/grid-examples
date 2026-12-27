package service

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/store"
)

func TestPeerDeliveryPagePreservesRacingAppend(t *testing.T) {
	app, err := NewApp(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first, err := app.PostSync("demo", "alice", "", "AQ==", "browser", "", "")
	if err != nil {
		t.Fatal(err)
	}
	// Intent: Make an append race the captured view deterministically. The
	// cursor must come from that view even though the live log has advanced. Source: DI-hufif.
	captured := app.log.EntriesSince(0)
	if _, err := app.log.Append([]byte("fictional unrelated entry"), "excluded-profile"); err != nil {
		t.Fatal(err)
	}
	later, err := app.PostSync("demo", "alice", "", "Ag==", "browser", "", "")
	if err != nil {
		t.Fatal(err)
	}
	page, next := app.peerDeliveryPage(captured, 0, 4)
	if len(page) != 1 || page[0].EnvelopeCID != first.EnvelopeCID || next != first.Offset+1 || next >= later.Offset {
		t.Fatalf("first page skipped its captured boundary: %+v next=%d", page, next)
	}
	page, next = app.peerDeliveryPage(app.log.EntriesSince(next), next, 4)
	if len(page) != 1 || page[0].EnvelopeCID != later.EnvelopeCID || next != later.Offset+1 {
		t.Fatalf("racing append missing from second page: %+v next=%d", page, next)
	}
	page, next = app.peerDeliveryPage(app.log.EntriesSince(0), 0, 1)
	if len(page) != 1 || page[0].EnvelopeCID != first.EnvelopeCID || next != later.Offset {
		t.Fatalf("capped page did not stop at the first unqueued eligible entry: %+v next=%d", page, next)
	}
}

func TestDTLSDeliveryLedgerAddPreservesStateOnWriteFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "peer.json")
	ledger, err := openDTLSDeliveryLedger(path)
	if err != nil {
		t.Fatal(err)
	}
	first := store.Entry{Offset: 0, EnvelopeCID: "fictional-first", RawBase64: "AQ=="}
	later := store.Entry{Offset: 1, EnvelopeCID: "fictional-later", RawBase64: "Ag=="}
	if err := ledger.add([]store.Entry{first}, 1); err != nil {
		t.Fatal(err)
	}
	if err := ledger.markFailed(first.EnvelopeCID, errors.New("fictional timeout")); err != nil {
		t.Fatal(err)
	}
	prior := dtlsDeliveryState{ScanOffset: ledger.state.ScanOffset, Pending: maps.Clone(ledger.state.Pending)}
	disk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Intent: Make the staging write fail without changing the durable file.
	// Both the new envelope and its cursor must remain uncommitted. Source: DI-hufif.
	if err := os.Mkdir(path+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := ledger.add([]store.Entry{first, later}, 2); err == nil {
		t.Fatal("admission unexpectedly succeeded with an unwritable staging path")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, disk) || ledger.state.ScanOffset != prior.ScanOffset || !maps.Equal(ledger.state.Pending, prior.Pending) {
		t.Fatalf("failed admission changed its memory or durable state: %v", err)
	}
	if err := os.Remove(path + ".tmp"); err != nil {
		t.Fatal(err)
	}
	if err := ledger.add([]store.Entry{first, later}, 2); err != nil {
		t.Fatal(err)
	}
	reopened, err := openDTLSDeliveryLedger(path)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.state.ScanOffset != 2 || len(reopened.state.Pending) != 2 ||
		reopened.state.Pending[first.EnvelopeCID] != prior.Pending[first.EnvelopeCID] ||
		reopened.state.Pending[later.EnvelopeCID] != (dtlsPendingRecord{Entry: later}) {
		t.Fatalf("retry did not durably commit both entries and cursor: %+v", reopened.state)
	}
}
