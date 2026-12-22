package service

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const documentLifecycleFileName = "document-lifecycle.json"
const maxDocumentImportBytes = maxChangeBytesLen / 2

// DocumentCreateRequest is the generic, client-neutral input accepted by the
// scriptable document create/import API. Source: DI-gofup.
type DocumentCreateRequest struct {
	Title          string
	Format         string
	Content        []byte
	Description    string
	Tags           []string
	Collections    []string
	IdempotencyKey string
}

// DocumentRecord is durable generic document discovery data. It deliberately
// contains no meeting, importer, or publication-specific fields. Source:
// DI-gofup.
type DocumentRecord struct {
	DocumentID    string   `json:"document_id"`
	Title         string   `json:"title"`
	Format        string   `json:"format"`
	Description   string   `json:"description,omitempty"`
	Tags          []string `json:"tags"`
	Collections   []string `json:"collections"`
	Bytes         int      `json:"bytes"`
	ContentSHA256 string   `json:"content_sha256"`
	CreatedAt     string   `json:"created_at"`
}

// ReviewSnapshot is an immutable, review/export artifact. It is distinct from
// publish-document exchanges so freezing reviewed minutes never publishes or
// announces them. Source: DI-gofup.
type ReviewSnapshot struct {
	SnapshotID    string `json:"snapshot_id"`
	DocumentID    string `json:"document_id"`
	Label         string `json:"label"`
	CreatedAt     string `json:"created_at"`
	Bytes         int    `json:"bytes"`
	ContentSHA256 string `json:"content_sha256"`
	TextCID       string `json:"text_cid"`
	ReplicaCID    string `json:"replica_cid"`
}

type lifecycleSnapshot struct {
	TextBase64    string `json:"text_base64"`
	ReplicaBase64 string `json:"replica_base64"`
	Offset        uint64 `json:"offset"`
}

type idempotentDocumentCreate struct {
	RequestSHA256 string `json:"request_sha256"`
	DocumentID    string `json:"document_id"`
}

// browserHandoffRecord contains only the digest of a browser-facing handoff.
// The raw bearer value is intentionally never durable so a lifecycle file,
// backup, or diagnostic cannot grant browser access. Source: DI-sokor.
type browserHandoffRecord struct {
	DocumentID    string `json:"document_id"`
	ParticipantID string `json:"participant_id"`
	ExpiresAt     string `json:"expires_at"`
	ConsumedAt    string `json:"consumed_at,omitempty"`
	// Intent: Bind the permission set to the view requested by the host
	// server when it created the handoff. Source: DI-mukuf.
	View string `json:"view,omitempty"`
	// Intent: Return the profile label only with the redeemed session and
	// keep it out of durable handoff state. Source: DI-lifir.
	DisplayName string `json:"-"`
}

type documentLifecycleState struct {
	Documents       map[string]DocumentRecord           `json:"documents"`
	Snapshots       map[string]ReviewSnapshot           `json:"snapshots"`
	SnapshotOrder   map[string][]string                 `json:"snapshot_order"`
	LiveSnapshots   map[string]lifecycleSnapshot        `json:"live_snapshots"`
	IdempotencyKeys map[string]idempotentDocumentCreate `json:"idempotency_keys"`
	BrowserHandoffs map[string]browserHandoffRecord     `json:"browser_handoffs"`
}

type documentLifecycleStore struct {
	path                string
	state               documentLifecycleState
	mu                  sync.Mutex
	handoffDisplayNames map[string]string
}

func openDocumentLifecycleStore(path string) (*documentLifecycleStore, error) {
	store := &documentLifecycleStore{path: path, state: documentLifecycleState{}}
	store.initializeMaps()
	bytes, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return store, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read document lifecycle: %w", err)
	}
	if err := json.Unmarshal(bytes, &store.state); err != nil {
		return nil, fmt.Errorf("decode document lifecycle: %w", err)
	}
	store.initializeMaps()
	return store, nil
}

func (store *documentLifecycleStore) initializeMaps() {
	if store.state.Documents == nil {
		store.state.Documents = map[string]DocumentRecord{}
	}
	if store.state.Snapshots == nil {
		store.state.Snapshots = map[string]ReviewSnapshot{}
	}
	if store.state.SnapshotOrder == nil {
		store.state.SnapshotOrder = map[string][]string{}
	}
	if store.state.LiveSnapshots == nil {
		store.state.LiveSnapshots = map[string]lifecycleSnapshot{}
	}
	if store.state.IdempotencyKeys == nil {
		store.state.IdempotencyKeys = map[string]idempotentDocumentCreate{}
	}
	if store.state.BrowserHandoffs == nil {
		store.state.BrowserHandoffs = map[string]browserHandoffRecord{}
	}
}

func (store *documentLifecycleStore) createBrowserHandoff(tokenHash string, record browserHandoffRecord, expiresAt time.Time) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	displayName := record.DisplayName
	record.DisplayName = ""
	store.state.BrowserHandoffs[tokenHash] = record
	if err := store.saveLocked(); err != nil {
		return err
	}
	if displayName != "" {
		// Intent: Label an authorized pending handoff only during its usable
		// lifetime, even if the browser never redeems it. Source: DI-lifir.
		if store.handoffDisplayNames == nil {
			store.handoffDisplayNames = make(map[string]string)
		}
		store.handoffDisplayNames[tokenHash] = displayName
		time.AfterFunc(time.Until(expiresAt), func() {
			store.mu.Lock()
			defer store.mu.Unlock()
			delete(store.handoffDisplayNames, tokenHash)
		})
	}
	return nil
}

func (store *documentLifecycleStore) consumeBrowserHandoff(tokenHash string, documentID string, participantID string, now time.Time) (browserHandoffRecord, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	record, found := store.state.BrowserHandoffs[tokenHash]
	if !found || record.DocumentID != documentID || record.ParticipantID != participantID || record.ConsumedAt != "" {
		return browserHandoffRecord{}, fmt.Errorf("browser handoff denied")
	}
	expiresAt, err := time.Parse(time.RFC3339, record.ExpiresAt)
	if err != nil || !now.Before(expiresAt) {
		return browserHandoffRecord{}, fmt.Errorf("browser handoff denied")
	}
	// Intent: Mark the matching opaque handoff consumed in the same durable
	// lifecycle write that verifies its binding so a replay cannot receive a
	// second capability set after a restart. Source: DI-sokor.
	record.ConsumedAt = now.UTC().Format(time.RFC3339Nano)
	store.state.BrowserHandoffs[tokenHash] = record
	if err := store.saveLocked(); err != nil {
		return browserHandoffRecord{}, err
	}
	record.DisplayName = store.handoffDisplayNames[tokenHash]
	delete(store.handoffDisplayNames, tokenHash)
	return record, nil
}

func (store *documentLifecycleStore) saveLocked() error {
	bytes, err := json.Marshal(store.state)
	if err != nil {
		return fmt.Errorf("encode document lifecycle: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(store.path), 0o700); err != nil {
		return fmt.Errorf("create document lifecycle directory: %w", err)
	}
	temporaryPath := store.path + ".tmp"
	if err := os.WriteFile(temporaryPath, bytes, 0o600); err != nil {
		return fmt.Errorf("write document lifecycle: %w", err)
	}
	if err := os.Rename(temporaryPath, store.path); err != nil {
		return fmt.Errorf("commit document lifecycle: %w", err)
	}
	return nil
}

func (store *documentLifecycleStore) liveSnapshots() map[string]DocumentSnapshot {
	store.mu.Lock()
	defer store.mu.Unlock()
	result := make(map[string]DocumentSnapshot, len(store.state.LiveSnapshots))
	for documentID, snapshot := range store.state.LiveSnapshots {
		result[documentID] = DocumentSnapshot{TextBase64: snapshot.TextBase64, ReplicaBase64: snapshot.ReplicaBase64, Offset: snapshot.Offset}
	}
	return result
}

func (store *documentLifecycleStore) saveLiveSnapshot(documentID string, snapshot DocumentSnapshot) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.state.LiveSnapshots[documentID] = lifecycleSnapshot{TextBase64: snapshot.TextBase64, ReplicaBase64: snapshot.ReplicaBase64, Offset: snapshot.Offset}
	return store.saveLocked()
}

func documentRequestHash(request DocumentCreateRequest) (string, error) {
	value, err := json.Marshal(struct {
		Title, Format, Description string
		Content                    string
		Tags, Collections          []string
	}{
		Title: request.Title, Format: request.Format, Description: request.Description,
		Content: base64.StdEncoding.EncodeToString(request.Content), Tags: request.Tags, Collections: request.Collections,
	})
	if err != nil {
		return "", fmt.Errorf("encode idempotent document request: %w", err)
	}
	digest := sha256.Sum256(value)
	return hex.EncodeToString(digest[:]), nil
}

func nextLifecycleID(prefix string) (string, error) {
	bytes := make([]byte, 12)
	if _, err := rand.Read(bytes); err != nil {
		return "", fmt.Errorf("generate %s id: %w", prefix, err)
	}
	return prefix + "-" + hex.EncodeToString(bytes), nil
}

func validateDocumentCreateRequest(request DocumentCreateRequest) error {
	if err := validateMetadataTitle(request.Title); err != nil {
		return err
	}
	if request.Format != "markdown" && request.Format != "text" {
		return fmt.Errorf("format must be markdown or text")
	}
	if len(request.Content) == 0 {
		return fmt.Errorf("content is required")
	}
	if len(request.Content) > maxDocumentImportBytes {
		return fmt.Errorf("content too large")
	}
	if !utf8.Valid(request.Content) {
		return fmt.Errorf("content must be valid UTF-8")
	}
	if err := validateMetadataDescription(request.Description); err != nil {
		return err
	}
	if err := validateMetadataLabels("tags", request.Tags); err != nil {
		return err
	}
	if err := validateMetadataLabels("collections", request.Collections); err != nil {
		return err
	}
	if len(request.IdempotencyKey) > 256 {
		return fmt.Errorf("idempotency key too long")
	}
	return nil
}

// ValidateDocumentCreateRequest exposes the exact generic create validation
// to local automation so dry-run results match the server's mutation rules.
// Source: DI-gofup.
func ValidateDocumentCreateRequest(request DocumentCreateRequest) error {
	return validateDocumentCreateRequest(request)
}

func (store *documentLifecycleStore) document(documentID string) (DocumentRecord, bool) {
	store.mu.Lock()
	defer store.mu.Unlock()
	record, ok := store.state.Documents[documentID]
	return cloneDocumentRecord(record), ok
}

func cloneDocumentRecord(record DocumentRecord) DocumentRecord {
	record.Tags = append([]string(nil), record.Tags...)
	record.Collections = append([]string(nil), record.Collections...)
	return record
}

func (store *documentLifecycleStore) list(query string, tag string, collection string, includeArchived bool, metadataLookup func(string) bool) []DocumentRecord {
	store.mu.Lock()
	defer store.mu.Unlock()
	needle := strings.ToLower(strings.TrimSpace(query))
	result := make([]DocumentRecord, 0, len(store.state.Documents))
	for _, record := range store.state.Documents {
		if !includeArchived && metadataLookup(record.DocumentID) {
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(record.Title+" "+record.Description+" "+strings.Join(record.Tags, " ")+" "+strings.Join(record.Collections, " ")), needle) {
			continue
		}
		if tag != "" && !slices.Contains(record.Tags, tag) {
			continue
		}
		if collection != "" && !slices.Contains(record.Collections, collection) {
			continue
		}
		result = append(result, cloneDocumentRecord(record))
	}
	slices.SortFunc(result, func(left, right DocumentRecord) int { return strings.Compare(left.DocumentID, right.DocumentID) })
	return result
}

func (store *documentLifecycleStore) snapshot(snapshotID string) (ReviewSnapshot, bool) {
	store.mu.Lock()
	defer store.mu.Unlock()
	record, ok := store.state.Snapshots[snapshotID]
	return record, ok
}

func (store *documentLifecycleStore) snapshots(documentID string) []ReviewSnapshot {
	store.mu.Lock()
	defer store.mu.Unlock()
	ids := store.state.SnapshotOrder[documentID]
	result := make([]ReviewSnapshot, 0, len(ids))
	for _, snapshotID := range ids {
		if record, ok := store.state.Snapshots[snapshotID]; ok {
			result = append(result, record)
		}
	}
	return result
}

func deterministicHTML(text []byte) []byte {
	return []byte("<!doctype html><meta charset=\"utf-8\"><pre>" + html.EscapeString(string(text)) + "</pre>\n")
}

func nowLifecycle() string { return time.Now().UTC().Format(time.RFC3339Nano) }
