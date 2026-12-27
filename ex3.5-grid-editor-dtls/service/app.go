package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ipfs/go-cid"

	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/awareness"
	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/cas"
	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/crdt"
	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/identity"
	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/metadata"
	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/protocol"
	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/protocols"
	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/publish"
	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/restore"
	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/store"
)

type Meta struct {
	LocalID       string `json:"local_id"`
	DocumentPCID  string `json:"document_pcid"`
	AwarenessPCID string `json:"awareness_pcid"`
	MetadataPCID  string `json:"metadata_pcid"`
	PublishPCID   string `json:"publish_pcid"`
	RestorePCID   string `json:"restore_pcid"`
	DataRoot      string `json:"data_root"`
}

type RelayState struct {
	DocumentID      string                `json:"document_id"`
	NextOffset      uint64                `json:"next_offset"`
	MessageCount    int                   `json:"message_count"`
	Awareness       []awareness.PeerState `json:"awareness"`
	TextBase64      string                `json:"text_base64,omitempty"`
	ReplicaBase64   string                `json:"replica_base64,omitempty"`
	SnapshotOffset  uint64                `json:"snapshot_offset,omitempty"`
	SnapshotPresent bool                  `json:"snapshot_present"`
	PeerDelivery    []PeerDeliveryStatus  `json:"peer_delivery"`
}

// PeerDeliveryStatus reports implementation-local direct-DTLS retry health.
// It is diagnostic evidence, not a protocol-visible promise. Source: DI-pirov.
type PeerDeliveryStatus struct {
	PeerFingerprint string `json:"peer_fingerprint"`
	Pending         int    `json:"pending"`
	Failed          int    `json:"failed"`
	LastError       string `json:"last_error,omitempty"`
}

type SyncFeed struct {
	DocumentID string            `json:"document_id"`
	Messages   []crdt.SyncRecord `json:"messages"`
	NextOffset uint64            `json:"next_offset"`
}

type peerResponse struct {
	Messages   []string `json:"messages"`
	NextOffset uint64   `json:"next_offset"`
}

type DocumentSnapshot struct {
	TextBase64    string
	ReplicaBase64 string
	Offset        uint64
}

type App struct {
	dataRoot             string
	identity             *identity.Identity
	remoteAccessToken    string
	log                  *store.Log
	cas                  *cas.Store
	observations         *store.ObservationLog
	admissionDiagnostics *store.AdmissionDiagnosticLog
	documentLifecycle    *documentLifecycleStore
	documentInitializer  DocumentInitializer
	documentPCID         cid.Cid
	awarenessPCID        cid.Cid
	metadataPCID         cid.Cid
	publishPCID          cid.Cid
	restorePCID          cid.Cid

	mu                 sync.Mutex
	documentCreateMu   sync.Mutex
	maxLamport         uint64
	seen               map[string]struct{}
	presence           map[string]awareness.Index
	syncFeeds          map[string][]crdt.SyncRecord
	syncSnapshots      map[string]DocumentSnapshot
	metadata           map[string]metadata.Record
	published          map[string][]publish.Record
	publishByCID       map[string]publish.Record
	onSyncChanged      func(string)
	onAwarenessChanged func(string)
}

func NewApp(dataRoot string, options ...AppOptions) (*App, error) {
	var option AppOptions
	if len(options) > 0 {
		option = options[0]
	}
	documentPCID, err := protocol.CIDForBytes(protocols.MustRead(protocols.LiveDocumentSpec))
	if err != nil {
		return nil, fmt.Errorf("document pCID: %w", err)
	}
	awarenessPCID, err := protocol.CIDForBytes(protocols.MustRead(protocols.LiveAwarenessSpec))
	if err != nil {
		return nil, fmt.Errorf("awareness pCID: %w", err)
	}
	metadataPCID, err := protocol.CIDForBytes(protocols.MustRead(protocols.DocumentMetadataSpec))
	if err != nil {
		return nil, fmt.Errorf("metadata pCID: %w", err)
	}
	publishPCID, err := protocol.CIDForBytes(protocols.MustRead(protocols.PublishDocumentSpec))
	if err != nil {
		return nil, fmt.Errorf("publish pCID: %w", err)
	}
	restorePCID, err := protocol.CIDForBytes(protocols.MustRead(protocols.RestorePublishedVersionSpec))
	if err != nil {
		return nil, fmt.Errorf("restore pCID: %w", err)
	}
	identityPath := filepath.Join(dataRoot, "identity_ed25519_seed")
	identityValue, err := identity.LoadOrCreate(identityPath)
	if err != nil {
		return nil, fmt.Errorf("load identity: %w", err)
	}
	casValue, err := cas.Open(filepath.Join(dataRoot, "cas"))
	if err != nil {
		return nil, fmt.Errorf("open cas: %w", err)
	}
	logValue, err := store.Open(filepath.Join(dataRoot, "message-log.jsonl"))
	if err != nil {
		return nil, fmt.Errorf("open log: %w", err)
	}
	observations, err := store.OpenObservationLog(filepath.Join(dataRoot, "observations.jsonl"))
	if err != nil {
		return nil, fmt.Errorf("open observations: %w", err)
	}
	admissionDiagnostics, err := store.OpenAdmissionDiagnosticLog(filepath.Join(dataRoot, "admission-diagnostics.jsonl"))
	if err != nil {
		return nil, fmt.Errorf("open admission diagnostics: %w", err)
	}
	documentLifecycle, err := openDocumentLifecycleStore(filepath.Join(dataRoot, documentLifecycleFileName))
	if err != nil {
		return nil, fmt.Errorf("open document lifecycle: %w", err)
	}
	if option.DocumentInitializer == nil {
		option.DocumentInitializer = NewNodeDocumentInitializer("node", filepath.Join("cmd", "grid-nvim-sidecar", "src", "document-initializer.mjs"))
	}
	app := &App{
		dataRoot:             dataRoot,
		identity:             identityValue,
		remoteAccessToken:    option.RemoteAccessToken,
		log:                  logValue,
		cas:                  casValue,
		observations:         observations,
		admissionDiagnostics: admissionDiagnostics,
		documentLifecycle:    documentLifecycle,
		documentInitializer:  option.DocumentInitializer,
		documentPCID:         documentPCID,
		awarenessPCID:        awarenessPCID,
		metadataPCID:         metadataPCID,
		publishPCID:          publishPCID,
		restorePCID:          restorePCID,
		seen:                 map[string]struct{}{},
		presence:             map[string]awareness.Index{},
		syncFeeds:            map[string][]crdt.SyncRecord{},
		syncSnapshots:        documentLifecycle.liveSnapshots(),
		metadata:             map[string]metadata.Record{},
		published:            map[string][]publish.Record{},
		publishByCID:         map[string]publish.Record{},
	}
	for _, entry := range logValue.All() {
		if err := app.replayEntry(entry); err != nil {
			return nil, fmt.Errorf("replay entry %d: %w", entry.Offset, err)
		}
	}
	return app, nil
}

func (app *App) Meta() Meta {
	return Meta{
		LocalID:       app.identity.KeyID(),
		DocumentPCID:  app.documentPCID.String(),
		AwarenessPCID: app.awarenessPCID.String(),
		MetadataPCID:  app.metadataPCID.String(),
		PublishPCID:   app.publishPCID.String(),
		RestorePCID:   app.restorePCID.String(),
		DataRoot:      app.dataRoot,
	}
}

func (app *App) SetLiveChangeHooks(onSyncChanged func(string), onAwarenessChanged func(string)) {
	app.mu.Lock()
	defer app.mu.Unlock()
	app.onSyncChanged = onSyncChanged
	app.onAwarenessChanged = onAwarenessChanged
}

// Intent: Keep the relay non-canonical by signing and relaying exact Automerge
// change bytes while letting embodiments optionally publish their latest
// replica snapshot for faster late-join bootstrap. Source: DI-ramuv; DI-lumek;
// DI-larok; DI-gafit
func (app *App) PostSync(documentID string, participantID string, recipientID string, messageBase64 string, embodiment string, textBase64 string, replicaBase64 string) (crdt.SyncRecord, error) {
	if err := validateDocumentID(documentID); err != nil {
		return crdt.SyncRecord{}, err
	}
	if err := validateParticipantID(participantID); err != nil {
		return crdt.SyncRecord{}, err
	}
	if err := validateRecipientID(recipientID); err != nil {
		return crdt.SyncRecord{}, err
	}
	if err := validateEmbodiment(embodiment); err != nil {
		return crdt.SyncRecord{}, err
	}
	if textBase64 != "" && replicaBase64 == "" {
		return crdt.SyncRecord{}, fmt.Errorf("sync snapshot text requires replica bytes")
	}
	messageBytes, err := base64.StdEncoding.DecodeString(messageBase64)
	if err != nil {
		return crdt.SyncRecord{}, fmt.Errorf("decode change bytes: %w", err)
	}
	if err := validateChangeBytes(messageBytes); err != nil {
		return crdt.SyncRecord{}, err
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	// Intent: Return the first accepted local receipt before allocating another
	// envelope or updating a snapshot for an already accepted change. Source: DI-mafan.
	if record, err := app.findAcceptedLocalSync(documentID, participantID, recipientID, base64.StdEncoding.EncodeToString(messageBytes)); err != nil || record.EnvelopeCID != "" {
		return record, err
	}
	app.maxLamport++
	message := crdt.Message{
		Kind:          "change",
		DocumentID:    documentID,
		Author:        app.identity.KeyID(),
		ParticipantID: participantID,
		RecipientID:   recipientID,
		ChangeBytes:   messageBytes,
		Lamport:       app.maxLamport,
		Embodiment:    embodiment,
	}
	envelopeBytes, err := app.makeSignedEnvelope(app.documentPCID, message)
	if err != nil {
		return crdt.SyncRecord{}, fmt.Errorf("sign document change: %w", err)
	}
	record, err := app.ingestEnvelopeLocked(envelopeBytes, nil)
	if err != nil {
		return crdt.SyncRecord{}, err
	}
	if replicaBase64 != "" {
		snapshot := DocumentSnapshot{
			TextBase64:    textBase64,
			ReplicaBase64: replicaBase64,
			Offset:        record.Offset + 1,
		}
		app.syncSnapshots[documentID] = snapshot
		if err := app.documentLifecycle.saveLiveSnapshot(documentID, snapshot); err != nil {
			return crdt.SyncRecord{}, fmt.Errorf("persist document snapshot: %w", err)
		}
	}
	return record, nil
}

func (app *App) findAcceptedLocalSync(documentID, participantID, recipientID, messageBase64 string) (crdt.SyncRecord, error) {
	for _, record := range app.syncFeeds[documentID] {
		if record.Author != app.identity.KeyID() || record.ParticipantID != participantID ||
			record.RecipientID != recipientID || record.MessageBase64 != messageBase64 {
			continue
		}
		// Intent: A restore also projects a change into the feed. Only receipts
		// for the local live-document submission are eligible here. Source: DI-mafan.
		encoded, err := app.cas.Get(record.EnvelopeCID)
		if err != nil {
			return crdt.SyncRecord{}, fmt.Errorf("load accepted sync envelope: %w", err)
		}
		envelope, err := protocol.ParseEnvelope(encoded)
		if err != nil {
			return crdt.SyncRecord{}, fmt.Errorf("parse accepted sync envelope: %w", err)
		}
		if envelope.PCID.String() == app.documentPCID.String() {
			return record, nil
		}
	}
	return crdt.SyncRecord{}, nil
}

func (app *App) UpdateSyncSnapshot(documentID string, textBase64 string, replicaBase64 string) error {
	if err := validateDocumentID(documentID); err != nil {
		return err
	}
	if textBase64 == "" {
		return fmt.Errorf("snapshot text is required")
	}
	if replicaBase64 == "" {
		return fmt.Errorf("snapshot replica bytes are required")
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	// Intent: Let a caught-up embodiment publish an authoritative relay snapshot
	// for old histories that predate inline snapshot posts, so later browsers do
	// not have to replay the full change log before they can render the current
	// shared document. Source: DI-ramuv; DI-lumek; DI-gafit
	snapshot := DocumentSnapshot{
		TextBase64:    textBase64,
		ReplicaBase64: replicaBase64,
		Offset:        app.log.NextOffset(),
	}
	app.syncSnapshots[documentID] = snapshot
	if err := app.documentLifecycle.saveLiveSnapshot(documentID, snapshot); err != nil {
		return fmt.Errorf("persist document snapshot: %w", err)
	}
	return nil
}

var errSnapshotCursorConflict = errors.New("snapshot cursor conflicts with accepted document state")

// UpdateSyncSnapshotAtCursor stores the submitted replica at its applied cursor.
// Intent: Serialize the cursor check with acceptance so an intervening document
// append cannot move the replay boundary past a change absent from the replica. Source: DI-tonad.
func (app *App) UpdateSyncSnapshotAtCursor(documentID, textBase64, replicaBase64 string, appliedCursor uint64) error {
	if err := validateDocumentID(documentID); err != nil {
		return err
	}
	if textBase64 == "" || replicaBase64 == "" {
		return fmt.Errorf("snapshot text and replica bytes are required")
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	if appliedCursor > app.log.NextOffset() {
		return fmt.Errorf("applied_cursor is beyond the accepted log head")
	}
	previous, hasSnapshot := app.syncSnapshots[documentID]
	if hasSnapshot && appliedCursor <= previous.Offset {
		if appliedCursor == previous.Offset && textBase64 == previous.TextBase64 && replicaBase64 == previous.ReplicaBase64 {
			return nil
		}
		return errSnapshotCursorConflict
	}
	records := app.syncFeeds[documentID]
	if len(records) > 0 && records[len(records)-1].Offset >= appliedCursor {
		return errSnapshotCursorConflict
	}
	snapshot := DocumentSnapshot{TextBase64: textBase64, ReplicaBase64: replicaBase64, Offset: appliedCursor}
	if err := app.documentLifecycle.saveLiveSnapshot(documentID, snapshot); err != nil {
		return fmt.Errorf("persist document snapshot: %w", err)
	}
	app.syncSnapshots[documentID] = snapshot
	return nil
}

func (app *App) UpdateAwareness(documentID string, participantID string, cursor int, head int, typing bool, displayName string, color string, embodiment string, replicaCID string) error {
	if err := validateDocumentID(documentID); err != nil {
		return err
	}
	if err := validateParticipantID(participantID); err != nil {
		return err
	}
	if err := validateCursorValue("cursor", cursor); err != nil {
		return err
	}
	if err := validateCursorValue("head", head); err != nil {
		return err
	}
	if err := validateDisplayName(displayName); err != nil {
		return err
	}
	if err := validateColor(color); err != nil {
		return err
	}
	if err := validateEmbodiment(embodiment); err != nil {
		return err
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	app.maxLamport++
	message := awareness.Message{
		Kind:          "state",
		DocumentID:    documentID,
		Author:        app.identity.KeyID(),
		ParticipantID: participantID,
		DisplayName:   displayName,
		Color:         color,
		Cursor:        cursor,
		Head:          head,
		Typing:        typing,
		Lamport:       app.maxLamport,
		Embodiment:    embodiment,
		ReplicaCID:    replicaCID,
	}
	envelopeBytes, err := app.makeSignedEnvelope(app.awarenessPCID, message)
	if err != nil {
		return fmt.Errorf("sign awareness message: %w", err)
	}
	_, err = app.ingestEnvelopeLocked(envelopeBytes, nil)
	return err
}

// Intent: Keep document-management metadata as a relay-signed current-time
// state instead of leaving description, tags, archive, and favorites purely in
// browser storage. Source: DI-loruk; DI-sukip
func (app *App) UpdateMetadata(documentID string, participantID string, title string, description string, summary string, tags []string, collections []string, favorite bool, archived bool, embodiment string) (metadata.Record, error) {
	if err := validateDocumentID(documentID); err != nil {
		return metadata.Record{}, err
	}
	if err := validateParticipantID(participantID); err != nil {
		return metadata.Record{}, err
	}
	if err := validateMetadataTitle(title); err != nil {
		return metadata.Record{}, err
	}
	if err := validateMetadataDescription(description); err != nil {
		return metadata.Record{}, err
	}
	if err := validateMetadataSummary(summary); err != nil {
		return metadata.Record{}, err
	}
	if err := validateMetadataLabels("tags", tags); err != nil {
		return metadata.Record{}, err
	}
	if err := validateMetadataLabels("collections", collections); err != nil {
		return metadata.Record{}, err
	}
	if err := validateEmbodiment(embodiment); err != nil {
		return metadata.Record{}, err
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	app.maxLamport++
	message := metadata.Message{
		Kind:          "metadata",
		DocumentID:    documentID,
		Author:        app.identity.KeyID(),
		ParticipantID: participantID,
		Title:         title,
		Description:   description,
		Summary:       summary,
		Tags:          append([]string(nil), tags...),
		Collections:   append([]string(nil), collections...),
		Favorite:      favorite,
		Archived:      archived,
		UpdatedAt:     time.Now().Format(time.RFC3339Nano),
		Lamport:       app.maxLamport,
		Embodiment:    embodiment,
	}
	envelopeBytes, err := app.makeSignedEnvelope(app.metadataPCID, message)
	if err != nil {
		return metadata.Record{}, fmt.Errorf("sign metadata message: %w", err)
	}
	return app.ingestMetadataEnvelopeLocked(envelopeBytes, nil)
}

// Intent: Make publish a separate current-time relay action that signs a
// durable manifest referencing CAS-backed bytes, rather than overloading live
// editing state or browser-local snapshot storage. Source: DI-tavul; DI-gosaf
func (app *App) PublishDocument(documentID string, participantID string, sourceKind string, sourceVersionID string, sourceVersionName string, title string, summary string, textBytes []byte, replicaBytes []byte, embodiment string) (publish.Record, error) {
	if err := validateDocumentID(documentID); err != nil {
		return publish.Record{}, err
	}
	if err := validateParticipantID(participantID); err != nil {
		return publish.Record{}, err
	}
	if err := validatePublishSourceKind(sourceKind); err != nil {
		return publish.Record{}, err
	}
	if err := validatePublishTitle(title); err != nil {
		return publish.Record{}, err
	}
	if err := validatePublishSummary(summary); err != nil {
		return publish.Record{}, err
	}
	if err := validatePublishBytes("text", textBytes); err != nil {
		return publish.Record{}, err
	}
	if err := validatePublishBytes("replica", replicaBytes); err != nil {
		return publish.Record{}, err
	}
	if err := validateEmbodiment(embodiment); err != nil {
		return publish.Record{}, err
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	textCID, err := app.cas.Put(textBytes)
	if err != nil {
		return publish.Record{}, fmt.Errorf("persist publish text: %w", err)
	}
	replicaCID, err := app.cas.Put(replicaBytes)
	if err != nil {
		return publish.Record{}, fmt.Errorf("persist publish replica: %w", err)
	}
	app.maxLamport++
	message := publish.Message{
		Kind:              "publish",
		DocumentID:        documentID,
		Author:            app.identity.KeyID(),
		ParticipantID:     participantID,
		SourceKind:        sourceKind,
		SourceVersionID:   sourceVersionID,
		SourceVersionName: sourceVersionName,
		Title:             title,
		Summary:           summary,
		TextCID:           textCID,
		ReplicaCID:        replicaCID,
		PublishedAt:       time.Now().Format(time.RFC3339Nano),
		Lamport:           app.maxLamport,
		Embodiment:        embodiment,
	}
	envelopeBytes, err := app.makeSignedEnvelope(app.publishPCID, message)
	if err != nil {
		return publish.Record{}, fmt.Errorf("sign publish manifest: %w", err)
	}
	record, err := app.ingestPublishEnvelopeLocked(envelopeBytes, nil)
	if err != nil {
		return publish.Record{}, err
	}
	return record, nil
}

// Intent: Preserve a user-directed published-version restoration as one
// append-only, provenance-bearing promise whose replay also supplies the exact
// live CRDT change. Source: DI-hihok; DI-tibum.
func (app *App) RestorePublishedVersion(documentID string, participantID string, sourceManifestCID string, liveChangeBase64 string, embodiment string) (restore.Record, error) {
	if err := validateDocumentID(documentID); err != nil {
		return restore.Record{}, err
	}
	if err := validateParticipantID(participantID); err != nil {
		return restore.Record{}, err
	}
	if err := validateEmbodiment(embodiment); err != nil {
		return restore.Record{}, err
	}
	liveChangeBytes, err := base64.StdEncoding.DecodeString(liveChangeBase64)
	if err != nil {
		return restore.Record{}, fmt.Errorf("decode restore change bytes: %w", err)
	}
	if err := validateChangeBytes(liveChangeBytes); err != nil {
		return restore.Record{}, err
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	if record, ok := app.publishByCID[sourceManifestCID]; !ok || record.DocumentID != documentID {
		return restore.Record{}, fmt.Errorf("restore source manifest not found for document")
	}
	app.maxLamport++
	message := restore.Message{
		Kind:              "restore",
		DocumentID:        documentID,
		Author:            app.identity.KeyID(),
		ParticipantID:     participantID,
		SourceManifestCID: sourceManifestCID,
		LiveChangeBytes:   liveChangeBytes,
		RestoredAt:        time.Now().Format(time.RFC3339Nano),
		Lamport:           app.maxLamport,
		Embodiment:        embodiment,
	}
	envelopeBytes, err := app.makeSignedEnvelope(app.restorePCID, message)
	if err != nil {
		return restore.Record{}, fmt.Errorf("sign restore promise: %w", err)
	}
	syncRecord, err := app.ingestEnvelopeLocked(envelopeBytes, nil)
	if err != nil {
		return restore.Record{}, err
	}
	return restore.Record{
		Offset:            syncRecord.Offset,
		EnvelopeCID:       syncRecord.EnvelopeCID,
		DocumentID:        documentID,
		ParticipantID:     participantID,
		Author:            app.identity.KeyID(),
		SourceManifestCID: sourceManifestCID,
		MessageBase64:     syncRecord.MessageBase64,
		Embodiment:        embodiment,
		ReceivedAt:        syncRecord.ReceivedAt,
	}, nil
}

func (app *App) SyncFeed(documentID string, since uint64, limit int) SyncFeed {
	app.mu.Lock()
	defer app.mu.Unlock()
	records := app.syncFeeds[documentID]
	filtered := make([]crdt.SyncRecord, 0, clampFeedLimit(limit))
	nextOffset := app.log.NextOffset()
	for _, record := range records {
		if record.Offset >= since {
			if len(filtered) >= clampFeedLimit(limit) {
				nextOffset = record.Offset
				break
			}
			filtered = append(filtered, record)
		}
	}
	if len(filtered) > 0 && nextOffset == app.log.NextOffset() {
		nextOffset = filtered[len(filtered)-1].Offset + 1
	}
	if len(filtered) == 0 {
		nextOffset = app.log.NextOffset()
	}
	return SyncFeed{
		DocumentID: documentID,
		Messages:   filtered,
		NextOffset: nextOffset,
	}
}

func (app *App) AwarenessState(documentID string) []awareness.PeerState {
	app.mu.Lock()
	defer app.mu.Unlock()
	return app.awarenessLocked(documentID)
}

func (app *App) State(documentID string) RelayState {
	app.mu.Lock()
	defer app.mu.Unlock()
	snapshot := app.syncSnapshots[documentID]
	return RelayState{
		DocumentID:      documentID,
		NextOffset:      app.log.NextOffset(),
		MessageCount:    len(app.syncFeeds[documentID]),
		Awareness:       app.awarenessLocked(documentID),
		TextBase64:      snapshot.TextBase64,
		ReplicaBase64:   snapshot.ReplicaBase64,
		SnapshotOffset:  snapshot.Offset,
		SnapshotPresent: snapshot.ReplicaBase64 != "",
		PeerDelivery:    app.peerDeliveryStatus(),
	}
}

func (app *App) peerDeliveryStatus() []PeerDeliveryStatus {
	ledgerDirectory := filepath.Join(app.dataRoot, "dtls", "peers")
	directoryEntries, err := os.ReadDir(ledgerDirectory)
	if err != nil {
		return nil
	}
	statuses := make([]PeerDeliveryStatus, 0, len(directoryEntries))
	for _, directoryEntry := range directoryEntries {
		if directoryEntry.IsDir() || !strings.HasSuffix(directoryEntry.Name(), ".json") {
			continue
		}
		ledger, err := openDTLSDeliveryLedger(filepath.Join(ledgerDirectory, directoryEntry.Name()))
		if err != nil {
			continue
		}
		summary := ledger.summary()
		statuses = append(statuses, PeerDeliveryStatus{
			PeerFingerprint: strings.TrimSuffix(directoryEntry.Name(), ".json"),
			Pending:         summary.Pending,
			Failed:          summary.Failed,
			LastError:       summary.LastError,
		})
	}
	slices.SortFunc(statuses, func(left, right PeerDeliveryStatus) int {
		return strings.Compare(left.PeerFingerprint, right.PeerFingerprint)
	})
	return statuses
}

func (app *App) Published(documentID string) []publish.Record {
	app.mu.Lock()
	defer app.mu.Unlock()
	records := app.published[documentID]
	if len(records) == 0 {
		return []publish.Record{}
	}
	return append([]publish.Record(nil), records...)
}

func (app *App) Metadata(documentID string) metadata.Record {
	app.mu.Lock()
	defer app.mu.Unlock()
	return cloneMetadataRecord(app.metadata[documentID], documentID)
}

// CreateDocument turns supplied Markdown or text into an ordinary signed live
// document. Import is not publication: it creates a normal editable document
// with generic metadata and a valid Automerge replica. Source: DI-gofup.
func (app *App) CreateDocument(request DocumentCreateRequest) (DocumentRecord, bool, error) {
	if err := validateDocumentCreateRequest(request); err != nil {
		return DocumentRecord{}, false, err
	}
	// Intent: Serialize document creation so an idempotent retry that arrives
	// concurrently cannot leave an extra live document behind before the first
	// request records its durable idempotency result. Source: DI-gofup.
	app.documentCreateMu.Lock()
	defer app.documentCreateMu.Unlock()
	requestHash, err := documentRequestHash(request)
	if err != nil {
		return DocumentRecord{}, false, err
	}
	if request.IdempotencyKey != "" {
		app.documentLifecycle.mu.Lock()
		existing, found := app.documentLifecycle.state.IdempotencyKeys[request.IdempotencyKey]
		if found {
			record, exists := app.documentLifecycle.state.Documents[existing.DocumentID]
			app.documentLifecycle.mu.Unlock()
			if existing.RequestSHA256 != requestHash {
				return DocumentRecord{}, false, fmt.Errorf("idempotency key conflicts with an earlier document create")
			}
			if !exists {
				return DocumentRecord{}, false, fmt.Errorf("idempotency record has no document")
			}
			return cloneDocumentRecord(record), false, nil
		}
		app.documentLifecycle.mu.Unlock()
	}
	initialized, err := app.documentInitializer.Initialize(request.Content)
	if err != nil {
		return DocumentRecord{}, false, fmt.Errorf("initialize collaborative document: %w", err)
	}
	documentID, err := nextLifecycleID("document")
	if err != nil {
		return DocumentRecord{}, false, err
	}
	if _, err := app.PostSync(documentID, "document-service", "", initialized.ChangeBase64, "api", base64.StdEncoding.EncodeToString(request.Content), initialized.ReplicaBase64); err != nil {
		return DocumentRecord{}, false, fmt.Errorf("persist initial document change: %w", err)
	}
	if err := app.UpdateSyncSnapshot(documentID, base64.StdEncoding.EncodeToString(request.Content), initialized.ReplicaBase64); err != nil {
		return DocumentRecord{}, false, fmt.Errorf("persist initial document replica: %w", err)
	}
	if _, err := app.UpdateMetadata(documentID, "document-service", request.Title, request.Description, "", request.Tags, request.Collections, false, false, "api"); err != nil {
		return DocumentRecord{}, false, fmt.Errorf("persist document metadata: %w", err)
	}
	digest := sha256.Sum256(request.Content)
	record := DocumentRecord{
		DocumentID: documentID, Title: request.Title, Format: request.Format,
		Description: request.Description, Tags: append([]string(nil), request.Tags...), Collections: append([]string(nil), request.Collections...),
		Bytes: len(request.Content), ContentSHA256: hex.EncodeToString(digest[:]), CreatedAt: nowLifecycle(),
	}
	app.documentLifecycle.mu.Lock()
	defer app.documentLifecycle.mu.Unlock()
	if request.IdempotencyKey != "" {
		if existing, found := app.documentLifecycle.state.IdempotencyKeys[request.IdempotencyKey]; found {
			if existing.RequestSHA256 != requestHash {
				return DocumentRecord{}, false, fmt.Errorf("idempotency key conflicts with an earlier document create")
			}
			if previous, exists := app.documentLifecycle.state.Documents[existing.DocumentID]; exists {
				return cloneDocumentRecord(previous), false, nil
			}
		}
		app.documentLifecycle.state.IdempotencyKeys[request.IdempotencyKey] = idempotentDocumentCreate{RequestSHA256: requestHash, DocumentID: documentID}
	}
	app.documentLifecycle.state.Documents[documentID] = record
	if err := app.documentLifecycle.saveLocked(); err != nil {
		return DocumentRecord{}, false, err
	}
	return cloneDocumentRecord(record), true, nil
}

func (app *App) Document(documentID string) (DocumentRecord, bool) {
	return app.documentLifecycle.document(documentID)
}

func (app *App) Documents(query, tag, collection string, includeArchived bool, limit int) []DocumentRecord {
	records := app.documentLifecycle.list(query, tag, collection, includeArchived, func(documentID string) bool { return app.Metadata(documentID).Archived })
	if limit > 0 && len(records) > limit {
		return records[:limit]
	}
	return records
}

// CreateReviewSnapshot freezes the current durable replica without changing
// the live document or creating a published exchange. Source: DI-gofup.
func (app *App) CreateReviewSnapshot(documentID string, label string) (ReviewSnapshot, error) {
	if _, found := app.Document(documentID); !found {
		return ReviewSnapshot{}, fmt.Errorf("document not found")
	}
	if strings.TrimSpace(label) == "" {
		return ReviewSnapshot{}, fmt.Errorf("snapshot label is required")
	}
	if len(label) > maxMetadataTitleLen {
		return ReviewSnapshot{}, fmt.Errorf("snapshot label too long")
	}
	state := app.State(documentID)
	if !state.SnapshotPresent {
		return ReviewSnapshot{}, fmt.Errorf("document has no durable collaborative snapshot")
	}
	textBytes, err := base64.StdEncoding.DecodeString(state.TextBase64)
	if err != nil {
		return ReviewSnapshot{}, fmt.Errorf("decode snapshot text: %w", err)
	}
	replicaBytes, err := base64.StdEncoding.DecodeString(state.ReplicaBase64)
	if err != nil {
		return ReviewSnapshot{}, fmt.Errorf("decode snapshot replica: %w", err)
	}
	textCID, err := app.cas.Put(textBytes)
	if err != nil {
		return ReviewSnapshot{}, fmt.Errorf("persist review text: %w", err)
	}
	replicaCID, err := app.cas.Put(replicaBytes)
	if err != nil {
		return ReviewSnapshot{}, fmt.Errorf("persist review replica: %w", err)
	}
	snapshotID, err := nextLifecycleID("snapshot")
	if err != nil {
		return ReviewSnapshot{}, err
	}
	digest := sha256.Sum256(textBytes)
	snapshot := ReviewSnapshot{SnapshotID: snapshotID, DocumentID: documentID, Label: label, CreatedAt: nowLifecycle(), Bytes: len(textBytes), ContentSHA256: hex.EncodeToString(digest[:]), TextCID: textCID, ReplicaCID: replicaCID}
	app.documentLifecycle.mu.Lock()
	defer app.documentLifecycle.mu.Unlock()
	app.documentLifecycle.state.Snapshots[snapshotID] = snapshot
	app.documentLifecycle.state.SnapshotOrder[documentID] = append(app.documentLifecycle.state.SnapshotOrder[documentID], snapshotID)
	if err := app.documentLifecycle.saveLocked(); err != nil {
		return ReviewSnapshot{}, err
	}
	return snapshot, nil
}

func (app *App) ReviewSnapshot(snapshotID string) (ReviewSnapshot, bool) {
	return app.documentLifecycle.snapshot(snapshotID)
}
func (app *App) ReviewSnapshots(documentID string) []ReviewSnapshot {
	return app.documentLifecycle.snapshots(documentID)
}

func (app *App) ExportReviewSnapshot(snapshotID string, format string) ([]byte, error) {
	snapshot, found := app.ReviewSnapshot(snapshotID)
	if !found {
		return nil, fmt.Errorf("snapshot not found")
	}
	text, err := app.cas.Get(snapshot.TextCID)
	if err != nil {
		return nil, fmt.Errorf("read snapshot text: %w", err)
	}
	switch format {
	case "markdown", "text":
		return text, nil
	case "html":
		return deterministicHTML(text), nil
	default:
		return nil, fmt.Errorf("format must be markdown, text, or html")
	}
}

func (app *App) SearchMetadata(query string, includeArchived bool) []metadata.Record {
	app.mu.Lock()
	defer app.mu.Unlock()
	normalized := strings.ToLower(strings.TrimSpace(query))
	results := make([]metadata.Record, 0, len(app.metadata))
	for documentID, record := range app.metadata {
		if record.Archived && !includeArchived {
			continue
		}
		candidate := cloneMetadataRecord(record, documentID)
		if normalized != "" && !metadataMatches(candidate, normalized) {
			continue
		}
		results = append(results, candidate)
	}
	slices.SortFunc(results, func(left metadata.Record, right metadata.Record) int {
		if left.Favorite != right.Favorite {
			if left.Favorite {
				return -1
			}
			return 1
		}
		if left.DocumentID < right.DocumentID {
			return -1
		}
		if left.DocumentID > right.DocumentID {
			return 1
		}
		return 0
	})
	return results
}

// Intent: Resolve published exchange manifests through relay-local CAS reads so
// importers can fetch a durable handoff object and its referenced bytes
// without pretending publish/import is the same thing as live sync.
// Source: DI-tavul; DI-gosaf
func (app *App) ResolvePublished(envelopeCID string) (publish.Resolved, error) {
	app.mu.Lock()
	record, ok := app.publishByCID[envelopeCID]
	app.mu.Unlock()
	if !ok {
		return publish.Resolved{}, fmt.Errorf("published manifest not found")
	}
	textBytes, err := app.cas.Get(record.TextCID)
	if err != nil {
		return publish.Resolved{}, fmt.Errorf("resolve publish text: %w", err)
	}
	replicaBytes, err := app.cas.Get(record.ReplicaCID)
	if err != nil {
		return publish.Resolved{}, fmt.Errorf("resolve publish replica: %w", err)
	}
	return publish.Resolved{
		Record:        record,
		TextBase64:    base64.StdEncoding.EncodeToString(textBytes),
		ReplicaBase64: base64.StdEncoding.EncodeToString(replicaBytes),
	}, nil
}

func (app *App) awarenessLocked(documentID string) []awareness.PeerState {
	presenceIndex := app.presence[documentID]
	peers := make([]awareness.PeerState, 0, len(presenceIndex))
	for _, peer := range presenceIndex {
		peers = append(peers, peer)
	}
	slices.SortFunc(peers, func(left awareness.PeerState, right awareness.PeerState) int {
		if left.ParticipantID < right.ParticipantID {
			return -1
		}
		if left.ParticipantID > right.ParticipantID {
			return 1
		}
		return 0
	})
	return peers
}

func (app *App) PeerMessagesSince(offset uint64, limit int) ([]string, uint64) {
	entries, next := app.PeerEntriesSince(offset, limit)
	messages := make([]string, 0, len(entries))
	for _, entry := range entries {
		messages = append(messages, entry.RawBase64)
	}
	return messages, next
}

// PeerEntriesSince returns the persisted, peer-eligible envelopes together
// with the raw-log offset where the next scan must resume.
func (app *App) PeerEntriesSince(offset uint64, limit int) ([]store.Entry, uint64) {
	entries := app.log.EntriesSince(offset)
	maxEntries := clampFeedLimit(limit)
	messages := make([]store.Entry, 0, maxEntries)
	next := app.log.NextOffset()
	for _, entry := range entries {
		if !app.isPeerDeliveryEntry(entry) {
			continue
		}
		if len(messages) >= maxEntries {
			next = entry.Offset
			break
		}
		messages = append(messages, entry)
	}
	if len(messages) == 0 {
		return messages, app.log.NextOffset()
	}
	if next == app.log.NextOffset() {
		lastOffset := offset
		for _, entry := range entries {
			if app.isPeerDeliveryEntry(entry) {
				lastOffset = entry.Offset
			}
		}
		next = lastOffset + 1
	}
	return messages, next
}

func (app *App) isPeerDeliveryEntry(entry store.Entry) bool {
	// Intent: Keep the peer relay feed limited to live document, awareness,
	// and metadata traffic so publish/import exchange stays an explicit
	// URL-resolved path instead of silently piggybacking on live sync.
	// Source: DI-tavul; DI-gosaf; DI-hufif.
	return entry.PCID == app.documentPCID.String() || entry.PCID == app.awarenessPCID.String() || entry.PCID == app.metadataPCID.String()
}

func (app *App) peerDeliveryPage(entries []store.Entry, offset uint64, limit int) ([]store.Entry, uint64) {
	// Intent: Compute the queue page and cursor from one captured view. A later
	// append must remain visible to the next scan. Source: DI-hufif.
	maxEntries := clampFeedLimit(limit)
	messages := make([]store.Entry, 0, maxEntries)
	next := offset
	for _, entry := range entries {
		if !app.isPeerDeliveryEntry(entry) {
			continue
		}
		if len(messages) >= maxEntries {
			return messages, entry.Offset
		}
		messages = append(messages, entry)
		next = entry.Offset + 1
	}
	return messages, next
}

func (app *App) IngestRawBase64(raw string) error {
	envelopeBytes, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return fmt.Errorf("decode base64 envelope: %w", err)
	}
	if len(envelopeBytes) > maxChangeBytesLen*4 {
		return fmt.Errorf("envelope bytes too large")
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	_, err = app.ingestEnvelopeLocked(envelopeBytes, nil)
	if err != nil {
		if observationErr := app.recordRejectedEnvelopeLocked(envelopeBytes, err); observationErr != nil {
			return fmt.Errorf("%w (record rejected envelope: %v)", err, observationErr)
		}
	}
	return err
}

// RecordAdmissionDiagnostic records the relay's local admission decision
// without retaining bearer material or treating the decision as peer evidence.
// Source: DI-pazis; DI-lozut.
func (app *App) RecordAdmissionDiagnostic(transport string, reason string) error {
	app.mu.Lock()
	defer app.mu.Unlock()
	if err := app.admissionDiagnostics.Append(store.AdmissionDiagnostic{
		Kind:          "admission_denied",
		ObserverKeyID: app.identity.KeyID(),
		Transport:     transport,
		Reason:        reason,
	}); err != nil {
		return fmt.Errorf("append admission diagnostic: %w", err)
	}
	return nil
}

func (app *App) StartPeerPolling(ctx context.Context, peerURLs []string, interval time.Duration) {
	for _, peerURL := range peerURLs {
		peerURL := peerURL
		go app.pollPeer(ctx, peerURL, interval)
	}
}

// Intent: Keep the first inter-host relay path inspectable by polling peer
// signed-message feeds instead of hiding replication in the browser code.
// Source: DI-ramuv; DI-lumek
func (app *App) pollPeer(ctx context.Context, peerURL string, interval time.Duration) {
	client := &http.Client{Timeout: 4 * time.Second}
	offset := uint64(0)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		messages, next, err := app.fetchPeerMessages(client, peerURL, offset)
		if err == nil {
			for _, raw := range messages {
				if err := app.IngestRawBase64(raw); err != nil {
					log.Printf("grid-relay peer ingest error from %s: %v", peerURL, err)
					continue
				}
			}
			offset = next
		} else {
			log.Printf("grid-relay peer poll error from %s: %v", peerURL, err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (app *App) fetchPeerMessages(client *http.Client, peerURL string, offset uint64) ([]string, uint64, error) {
	response, err := client.Get(fmt.Sprintf("%s/api/peer/messages?since=%d", peerURL, offset))
	if err != nil {
		return nil, offset, err
	}
	var payload peerResponse
	// Intent: Keep the copied example's HTTP teardown explicit so verification
	// can prove close-path errors are not silently ignored. Source: DI-rokod
	decodeErr := json.NewDecoder(response.Body).Decode(&payload)
	closeErr := response.Body.Close()
	if decodeErr != nil {
		if closeErr != nil {
			return nil, offset, fmt.Errorf("decode peer response: %w (close body: %v)", decodeErr, closeErr)
		}
		return nil, offset, decodeErr
	}
	if closeErr != nil {
		return nil, offset, fmt.Errorf("close peer response body: %w", closeErr)
	}
	return payload.Messages, payload.NextOffset, nil
}

func (app *App) replayEntry(entry store.Entry) error {
	envelopeBytes, err := base64.StdEncoding.DecodeString(entry.RawBase64)
	if err != nil {
		return fmt.Errorf("decode replay envelope: %w", err)
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	_, err = app.ingestEnvelopeLocked(envelopeBytes, &entry)
	return err
}

func (app *App) makeSignedEnvelope(pcid cid.Cid, payload any) ([]byte, error) {
	payloadBytes, err := protocol.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal payload: %w", err)
	}
	envelope := protocol.NewEnvelope(pcid, payloadBytes, protocol.Proof{})
	signable, err := envelope.SignableBytes()
	if err != nil {
		return nil, fmt.Errorf("signable bytes: %w", err)
	}
	proof, err := app.identity.SignProof(signable)
	if err != nil {
		return nil, fmt.Errorf("sign proof: %w", err)
	}
	envelope.Proof = proof
	return envelope.Bytes()
}

// Intent: Rebuild relay awareness and CRDT feed indices only from exact signed
// envelope bytes so CAS, verification, replay, and peer polling all share the
// same object identity path. Source: DI-ramuv; DI-zegov; DI-larok
func (app *App) ingestEnvelopeLocked(envelopeBytes []byte, existing *store.Entry) (crdt.SyncRecord, error) {
	envelopeCID, err := protocol.CIDForBytes(envelopeBytes)
	if err != nil {
		return crdt.SyncRecord{}, fmt.Errorf("envelope cid: %w", err)
	}
	envelopeCIDString := envelopeCID.String()
	if _, ok := app.seen[envelopeCIDString]; ok {
		return crdt.SyncRecord{}, nil
	}
	envelope, err := protocol.ParseEnvelope(envelopeBytes)
	if err != nil {
		return crdt.SyncRecord{}, fmt.Errorf("parse envelope: %w", err)
	}
	signable, err := envelope.SignableBytes()
	if err != nil {
		return crdt.SyncRecord{}, fmt.Errorf("build signable bytes: %w", err)
	}
	if err := identity.VerifyProof(signable, envelope.Proof); err != nil {
		return crdt.SyncRecord{}, fmt.Errorf("verify proof: %w", err)
	}
	if err := app.validateEnvelopeLocked(envelope); err != nil {
		return crdt.SyncRecord{}, err
	}

	// Intent: Only a fully recognized and decodable profile can become accepted
	// CAS/log/replay input; rejected envelopes use the separate observation path.
	// Source: DI-pazis; DI-darif; DI-lubij.
	address, err := app.cas.Put(envelopeBytes)
	if err != nil {
		return crdt.SyncRecord{}, fmt.Errorf("persist cas object: %w", err)
	}
	if address != envelopeCIDString {
		return crdt.SyncRecord{}, fmt.Errorf("cas address mismatch: got %s want %s", address, envelopeCIDString)
	}
	entry := store.Entry{}
	if existing != nil {
		entry = *existing
	} else {
		entry, err = app.log.Append(envelopeBytes, envelope.PCID.String())
		if err != nil {
			return crdt.SyncRecord{}, fmt.Errorf("append log: %w", err)
		}
	}
	var record crdt.SyncRecord
	var syncDocumentID string
	var awarenessDocumentID string
	switch envelope.PCID.String() {
	case app.documentPCID.String():
		var message crdt.Message
		if err := protocol.Unmarshal(envelope.PayloadBytes, &message); err != nil {
			return crdt.SyncRecord{}, fmt.Errorf("decode document payload: %w", err)
		}
		// Intent: Bind relay attribution to the actual signing key so peers cannot
		// sign with one key while claiming another payload author identity.
		// Source: DI-rabod
		if message.Author != envelope.Proof.KeyID {
			return crdt.SyncRecord{}, fmt.Errorf("document author %q does not match proof key", message.Author)
		}
		record = crdt.SyncRecord{
			Offset:        entry.Offset,
			EnvelopeCID:   envelopeCIDString,
			ParticipantID: message.ParticipantID,
			RecipientID:   message.RecipientID,
			Author:        message.Author,
			MessageBase64: base64.StdEncoding.EncodeToString(message.ChangeBytes),
			Embodiment:    message.Embodiment,
			ReceivedAt:    entry.ReceivedAt,
		}
		app.syncFeeds[message.DocumentID] = append(app.syncFeeds[message.DocumentID], record)
		syncDocumentID = message.DocumentID
		if message.Lamport > app.maxLamport {
			app.maxLamport = message.Lamport
		}
	case app.publishPCID.String():
		_, err = app.ingestPublishEnvelopeLocked(envelopeBytes, &entry)
		if err != nil {
			return crdt.SyncRecord{}, err
		}
		return crdt.SyncRecord{}, nil
	case app.restorePCID.String():
		var message restore.Message
		if err := protocol.Unmarshal(envelope.PayloadBytes, &message); err != nil {
			return crdt.SyncRecord{}, fmt.Errorf("decode restore payload: %w", err)
		}
		record = crdt.SyncRecord{
			Offset:        entry.Offset,
			EnvelopeCID:   envelopeCIDString,
			ParticipantID: message.ParticipantID,
			Author:        message.Author,
			MessageBase64: base64.StdEncoding.EncodeToString(message.LiveChangeBytes),
			Embodiment:    message.Embodiment,
			ReceivedAt:    entry.ReceivedAt,
		}
		app.syncFeeds[message.DocumentID] = append(app.syncFeeds[message.DocumentID], record)
		syncDocumentID = message.DocumentID
		if message.Lamport > app.maxLamport {
			app.maxLamport = message.Lamport
		}
	case app.metadataPCID.String():
		_, err = app.ingestMetadataEnvelopeLocked(envelopeBytes, &entry)
		if err != nil {
			return crdt.SyncRecord{}, err
		}
		return crdt.SyncRecord{}, nil
	case app.awarenessPCID.String():
		var message awareness.Message
		if err := protocol.Unmarshal(envelope.PayloadBytes, &message); err != nil {
			return crdt.SyncRecord{}, fmt.Errorf("decode awareness payload: %w", err)
		}
		// Intent: Apply the same signer-to-author binding to awareness as document
		// messages so cursor/presence attribution cannot drift from the proof key.
		// Source: DI-rabod
		if message.Author != envelope.Proof.KeyID {
			return crdt.SyncRecord{}, fmt.Errorf("awareness author %q does not match proof key", message.Author)
		}
		observedAt, err := time.Parse(time.RFC3339Nano, entry.ReceivedAt)
		if err != nil {
			return crdt.SyncRecord{}, fmt.Errorf("parse awareness received_at: %w", err)
		}
		index, _ := awareness.Apply(app.presence[message.DocumentID], message, envelopeCIDString, observedAt)
		app.presence[message.DocumentID] = index
		awarenessDocumentID = message.DocumentID
		if message.Lamport > app.maxLamport {
			app.maxLamport = message.Lamport
		}
	default:
		return crdt.SyncRecord{}, fmt.Errorf("unknown pCID %s", envelope.PCID)
	}
	app.seen[envelopeCIDString] = struct{}{}
	if syncDocumentID != "" && app.onSyncChanged != nil {
		app.onSyncChanged(syncDocumentID)
	}
	if awarenessDocumentID != "" && app.onAwarenessChanged != nil {
		app.onAwarenessChanged(awarenessDocumentID)
	}
	return record, nil
}

func (app *App) validateEnvelopeLocked(envelope protocol.Envelope) error {
	switch envelope.PCID.String() {
	case app.documentPCID.String():
		var message crdt.Message
		if err := protocol.Unmarshal(envelope.PayloadBytes, &message); err != nil {
			return fmt.Errorf("decode document payload: %w", err)
		}
		if message.Author != envelope.Proof.KeyID {
			return fmt.Errorf("document author %q does not match proof key", message.Author)
		}
	case app.publishPCID.String():
		var message publish.Message
		if err := protocol.Unmarshal(envelope.PayloadBytes, &message); err != nil {
			return fmt.Errorf("decode publish payload: %w", err)
		}
		if message.Author != envelope.Proof.KeyID {
			return fmt.Errorf("publish author %q does not match proof key", message.Author)
		}
	case app.restorePCID.String():
		var message restore.Message
		if err := protocol.Unmarshal(envelope.PayloadBytes, &message); err != nil {
			return fmt.Errorf("decode restore payload: %w", err)
		}
		if message.Kind != "restore" {
			return fmt.Errorf("restore kind must be restore")
		}
		if message.Author != envelope.Proof.KeyID {
			return fmt.Errorf("restore author %q does not match proof key", message.Author)
		}
		if err := validateDocumentID(message.DocumentID); err != nil {
			return err
		}
		if err := validateParticipantID(message.ParticipantID); err != nil {
			return err
		}
		if err := validateChangeBytes(message.LiveChangeBytes); err != nil {
			return err
		}
		if record, ok := app.publishByCID[message.SourceManifestCID]; !ok || record.DocumentID != message.DocumentID {
			return fmt.Errorf("restore source manifest not found for document")
		}
	case app.metadataPCID.String():
		var message metadata.Message
		if err := protocol.Unmarshal(envelope.PayloadBytes, &message); err != nil {
			return fmt.Errorf("decode metadata payload: %w", err)
		}
		if message.Author != envelope.Proof.KeyID {
			return fmt.Errorf("metadata author %q does not match proof key", message.Author)
		}
	case app.awarenessPCID.String():
		var message awareness.Message
		if err := protocol.Unmarshal(envelope.PayloadBytes, &message); err != nil {
			return fmt.Errorf("decode awareness payload: %w", err)
		}
		if message.Author != envelope.Proof.KeyID {
			return fmt.Errorf("awareness author %q does not match proof key", message.Author)
		}
	default:
		return fmt.Errorf("unknown pCID %s", envelope.PCID)
	}
	return nil
}

func (app *App) recordRejectedEnvelopeLocked(envelopeBytes []byte, reason error) error {
	address, err := app.cas.Put(envelopeBytes)
	if err != nil {
		return fmt.Errorf("persist rejected envelope: %w", err)
	}
	observation := store.Observation{
		Kind:          "invalid_payload",
		ObserverKeyID: app.identity.KeyID(),
		RawCID:        address,
		Reason:        reason.Error(),
	}
	if envelope, parseErr := protocol.ParseEnvelope(envelopeBytes); parseErr == nil {
		observation.ObservedPCID = envelope.PCID.String()
	}
	switch {
	case strings.Contains(reason.Error(), "parse envelope"):
		observation.Kind = "malformed_input"
	case strings.Contains(reason.Error(), "verify proof"):
		observation.Kind = "invalid_proof"
	case strings.Contains(reason.Error(), "unknown pCID"):
		observation.Kind = "no_supported_handler"
	}
	if err := app.observations.Append(observation); err != nil {
		return fmt.Errorf("append observation: %w", err)
	}
	return nil
}

func (app *App) ingestPublishEnvelopeLocked(envelopeBytes []byte, existing *store.Entry) (publish.Record, error) {
	envelopeCID, err := protocol.CIDForBytes(envelopeBytes)
	if err != nil {
		return publish.Record{}, fmt.Errorf("publish envelope cid: %w", err)
	}
	envelopeCIDString := envelopeCID.String()
	if _, ok := app.seen[envelopeCIDString]; ok {
		return app.publishByCID[envelopeCIDString], nil
	}
	envelope, err := protocol.ParseEnvelope(envelopeBytes)
	if err != nil {
		return publish.Record{}, fmt.Errorf("parse publish envelope: %w", err)
	}
	signable, err := envelope.SignableBytes()
	if err != nil {
		return publish.Record{}, fmt.Errorf("build publish signable bytes: %w", err)
	}
	if err := identity.VerifyProof(signable, envelope.Proof); err != nil {
		return publish.Record{}, fmt.Errorf("verify publish proof: %w", err)
	}
	address, err := app.cas.Put(envelopeBytes)
	if err != nil {
		return publish.Record{}, fmt.Errorf("persist publish envelope: %w", err)
	}
	if address != envelopeCIDString {
		return publish.Record{}, fmt.Errorf("publish cas address mismatch: got %s want %s", address, envelopeCIDString)
	}
	entry := store.Entry{}
	if existing != nil {
		entry = *existing
	} else {
		entry, err = app.log.Append(envelopeBytes, envelope.PCID.String())
		if err != nil {
			return publish.Record{}, fmt.Errorf("append publish log: %w", err)
		}
	}
	var message publish.Message
	if err := protocol.Unmarshal(envelope.PayloadBytes, &message); err != nil {
		return publish.Record{}, fmt.Errorf("decode publish payload: %w", err)
	}
	if message.Author != envelope.Proof.KeyID {
		return publish.Record{}, fmt.Errorf("publish author %q does not match proof key", message.Author)
	}
	// Intent: Bind durable publish attribution to the verified signing key so a
	// relay-signed exchange manifest cannot claim a different author than the
	// key that actually signed it. Source: DI-tavul; DI-gosaf
	record := publish.Record{
		Offset:            entry.Offset,
		EnvelopeCID:       envelopeCIDString,
		DocumentID:        message.DocumentID,
		Author:            message.Author,
		ParticipantID:     message.ParticipantID,
		SourceKind:        message.SourceKind,
		SourceVersionID:   message.SourceVersionID,
		SourceVersionName: message.SourceVersionName,
		Title:             message.Title,
		Summary:           message.Summary,
		TextCID:           message.TextCID,
		ReplicaCID:        message.ReplicaCID,
		PublishedAt:       message.PublishedAt,
		Embodiment:        message.Embodiment,
		ReceivedAt:        entry.ReceivedAt,
	}
	app.published[message.DocumentID] = append(app.published[message.DocumentID], record)
	app.publishByCID[record.EnvelopeCID] = record
	if message.Lamport > app.maxLamport {
		app.maxLamport = message.Lamport
	}
	app.seen[envelopeCIDString] = struct{}{}
	return record, nil
}

func (app *App) ingestMetadataEnvelopeLocked(envelopeBytes []byte, existing *store.Entry) (metadata.Record, error) {
	envelopeCID, err := protocol.CIDForBytes(envelopeBytes)
	if err != nil {
		return metadata.Record{}, fmt.Errorf("metadata envelope cid: %w", err)
	}
	envelopeCIDString := envelopeCID.String()
	envelope, err := protocol.ParseEnvelope(envelopeBytes)
	if err != nil {
		return metadata.Record{}, fmt.Errorf("parse metadata envelope: %w", err)
	}
	var message metadata.Message
	if err := protocol.Unmarshal(envelope.PayloadBytes, &message); err != nil {
		return metadata.Record{}, fmt.Errorf("decode metadata payload: %w", err)
	}
	if _, ok := app.seen[envelopeCIDString]; ok {
		return cloneMetadataRecord(app.metadata[message.DocumentID], message.DocumentID), nil
	}
	signable, err := envelope.SignableBytes()
	if err != nil {
		return metadata.Record{}, fmt.Errorf("build metadata signable bytes: %w", err)
	}
	if err := identity.VerifyProof(signable, envelope.Proof); err != nil {
		return metadata.Record{}, fmt.Errorf("verify metadata proof: %w", err)
	}
	address, err := app.cas.Put(envelopeBytes)
	if err != nil {
		return metadata.Record{}, fmt.Errorf("persist metadata envelope: %w", err)
	}
	if address != envelopeCIDString {
		return metadata.Record{}, fmt.Errorf("metadata cas address mismatch: got %s want %s", address, envelopeCIDString)
	}
	entry := store.Entry{}
	if existing != nil {
		entry = *existing
	} else {
		entry, err = app.log.Append(envelopeBytes, envelope.PCID.String())
		if err != nil {
			return metadata.Record{}, fmt.Errorf("append metadata log: %w", err)
		}
	}
	if message.Author != envelope.Proof.KeyID {
		return metadata.Record{}, fmt.Errorf("metadata author %q does not match proof key", message.Author)
	}
	// Intent: Keep cross-document labels and descriptive fields relay-backed as
	// latest-state metadata so search, favorites, archive, and collections stay
	// shareable without pretending they are part of the live CRDT text stream.
	// Source: DI-loruk; DI-sukip
	record := metadata.Record{
		Offset:        entry.Offset,
		EnvelopeCID:   envelopeCIDString,
		DocumentID:    message.DocumentID,
		Author:        message.Author,
		ParticipantID: message.ParticipantID,
		Title:         message.Title,
		Description:   message.Description,
		Summary:       message.Summary,
		Tags:          append([]string(nil), message.Tags...),
		Collections:   append([]string(nil), message.Collections...),
		Favorite:      message.Favorite,
		Archived:      message.Archived,
		UpdatedAt:     message.UpdatedAt,
		Embodiment:    message.Embodiment,
		ReceivedAt:    entry.ReceivedAt,
		Lamport:       message.Lamport,
	}
	current := app.metadata[message.DocumentID]
	if metadataWins(record, current) {
		app.metadata[message.DocumentID] = record
	}
	if message.Lamport > app.maxLamport {
		app.maxLamport = message.Lamport
	}
	app.seen[envelopeCIDString] = struct{}{}
	return record, nil
}

func metadataWins(next metadata.Record, current metadata.Record) bool {
	if current.DocumentID == "" {
		return true
	}
	if next.Lamport != current.Lamport {
		return next.Lamport > current.Lamport
	}
	if next.Author != current.Author {
		return next.Author > current.Author
	}
	return next.EnvelopeCID > current.EnvelopeCID
}

func metadataMatches(record metadata.Record, query string) bool {
	values := []string{
		record.DocumentID,
		record.Title,
		record.Description,
		record.Summary,
		strings.Join(record.Tags, " "),
		strings.Join(record.Collections, " "),
	}
	for _, value := range values {
		if strings.Contains(strings.ToLower(value), query) {
			return true
		}
	}
	return false
}

func cloneMetadataRecord(record metadata.Record, documentID string) metadata.Record {
	record.DocumentID = firstNonEmpty(record.DocumentID, documentID)
	record.Tags = append([]string(nil), record.Tags...)
	record.Collections = append([]string(nil), record.Collections...)
	return record
}

func firstNonEmpty(left string, right string) string {
	if left != "" {
		return left
	}
	return right
}
