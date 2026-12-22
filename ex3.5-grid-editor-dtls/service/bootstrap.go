package service

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode"
)

const mutationCapabilityTTL = 30 * time.Minute
const documentLifecycleCapabilityID = "document-lifecycle"
const defaultBrowserHandoffTTL = 2 * time.Minute
const maximumBrowserHandoffTTL = 5 * time.Minute
const browserHandoffSessionTTL = 15 * time.Minute
const browserHandoffViewEmbed = "embed"

type AppOptions struct {
	RemoteAccessToken   string
	DocumentInitializer DocumentInitializer
}

type RemoteSession struct {
	DocumentID    string            `json:"document_id"`
	ParticipantID string            `json:"participant_id"`
	ExpiresAt     string            `json:"expires_at"`
	Capabilities  map[string]string `json:"capabilities"`
	DisplayName   string            `json:"display_name,omitempty"`
}

// BrowserHandoffRequest is the server-to-server request used to create a
// single browser admission for one document and one stable participant.
// Source: DI-sokor.
type BrowserHandoffRequest struct {
	DocumentID       string
	ParticipantID    string
	ExpiresInSeconds int
	View             string
	DisplayName      string
}

// BrowserHandoff contains the opaque, one-time value that may be sent to a
// browser. It never contains Grid Editor's bootstrap credential. Source:
// DI-sokor.
type BrowserHandoff struct {
	DocumentID    string `json:"document_id"`
	ParticipantID string `json:"participant_id"`
	ExpiresAt     string `json:"expires_at"`
	Token         string `json:"-"`
	View          string `json:"view,omitempty"`
}

func (app *App) RemoteAccessEnabled() bool {
	return app.remoteAccessToken != ""
}

func (app *App) ValidateRemoteAccessToken(raw string) bool {
	return app.remoteAccessToken != "" && raw != "" && raw == app.remoteAccessToken
}

func (app *App) IssueRemoteSession(documentID string, participantID string) (RemoteSession, error) {
	if !app.RemoteAccessEnabled() {
		return RemoteSession{}, fmt.Errorf("remote mutation bootstrap is disabled")
	}
	if err := validateDocumentID(documentID); err != nil {
		return RemoteSession{}, err
	}
	if err := validateParticipantID(participantID); err != nil {
		return RemoteSession{}, err
	}
	return app.issueRemoteSession(documentID, participantID, mutationCapabilityTTL, "")
}

func (app *App) issueRemoteSession(documentID string, participantID string, ttl time.Duration, view string) (RemoteSession, error) {
	// Intent: Keep remote bootstrap local and provisional while issuing
	// short-lived capabilities with exact profile audiences, including the
	// dedicated restore promise. Browser-handoff sessions deliberately use a
	// shorter TTL than the legacy bootstrap flow. Source: DI-povip; DI-nihiz;
	// DI-sokor
	syncToken, claims, err := issueMutationCapability(app.identity, participantID, documentID, app.documentPCID.String(), "mutate", ttl)
	if err != nil {
		return RemoteSession{}, err
	}
	awarenessToken, _, err := issueMutationCapability(app.identity, participantID, documentID, app.awarenessPCID.String(), "mutate", ttl)
	if err != nil {
		return RemoteSession{}, err
	}
	session := RemoteSession{
		DocumentID:    documentID,
		ParticipantID: participantID,
		ExpiresAt:     claims.ExpiresAt.UTC().Format(time.RFC3339Nano),
		Capabilities: map[string]string{
			"sync":      syncToken,
			"awareness": awarenessToken,
		},
	}
	// Intent: A host-authorized frame can edit its document and show
	// presence. The host retains review and export. Source: DI-mukuf.
	if view == browserHandoffViewEmbed {
		return session, nil
	}
	metadataToken, _, err := issueMutationCapability(app.identity, participantID, documentID, app.metadataPCID.String(), "mutate", ttl)
	if err != nil {
		return RemoteSession{}, err
	}
	publishToken, _, err := issueMutationCapability(app.identity, participantID, documentID, app.publishPCID.String(), "mutate", ttl)
	if err != nil {
		return RemoteSession{}, err
	}
	restoreToken, _, err := issueMutationCapability(app.identity, participantID, documentID, app.restorePCID.String(), "mutate", ttl)
	if err != nil {
		return RemoteSession{}, err
	}
	session.Capabilities["metadata"] = metadataToken
	session.Capabilities["publish"] = publishToken
	session.Capabilities["restore"] = restoreToken
	return session, nil
}

// CreateBrowserHandoff persists the hash of a random, one-time browser
// exchange value. The caller must already have authenticated with the
// long-lived server-to-server bootstrap credential. Source: DI-sokor.
func (app *App) CreateBrowserHandoff(request BrowserHandoffRequest) (BrowserHandoff, error) {
	if !app.RemoteAccessEnabled() {
		return BrowserHandoff{}, fmt.Errorf("remote mutation bootstrap is disabled")
	}
	if request.View != "" && request.View != browserHandoffViewEmbed {
		return BrowserHandoff{}, fmt.Errorf("invalid browser handoff view")
	}
	if err := validateDocumentID(request.DocumentID); err != nil {
		return BrowserHandoff{}, err
	}
	if _, found := app.Document(request.DocumentID); !found {
		return BrowserHandoff{}, fmt.Errorf("document not found")
	}
	if err := validateParticipantID(request.ParticipantID); err != nil {
		return BrowserHandoff{}, err
	}
	ttl := defaultBrowserHandoffTTL
	if request.ExpiresInSeconds != 0 {
		ttl = time.Duration(request.ExpiresInSeconds) * time.Second
	}
	if ttl <= 0 || ttl > maximumBrowserHandoffTTL {
		return BrowserHandoff{}, fmt.Errorf("handoff expiry must be between 1 and %d seconds", int(maximumBrowserHandoffTTL.Seconds()))
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return BrowserHandoff{}, fmt.Errorf("generate browser handoff: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	digest := sha256.Sum256([]byte(token))
	expiresAt := time.Now().UTC().Add(ttl)
	// Intent: Use the host's preferred profile name as plain presence text
	// for this embedded session. Source: DI-lifir.
	var displayName string
	if request.View == browserHandoffViewEmbed {
		displayName = normalizeBrowserDisplayName(request.DisplayName)
	}
	if err := app.documentLifecycle.createBrowserHandoff(hex.EncodeToString(digest[:]), browserHandoffRecord{
		DocumentID:    request.DocumentID,
		ParticipantID: request.ParticipantID,
		ExpiresAt:     expiresAt.Format(time.RFC3339Nano),
		View:          request.View,
		DisplayName:   displayName,
	}, expiresAt); err != nil {
		return BrowserHandoff{}, fmt.Errorf("save browser handoff: %w", err)
	}
	return BrowserHandoff{DocumentID: request.DocumentID, ParticipantID: request.ParticipantID, ExpiresAt: expiresAt.Format(time.RFC3339Nano), Token: token, View: request.View}, nil
}

// ConsumeBrowserHandoff turns one opaque, document-bound handoff into the
// normal scoped capabilities used by the browser's live transports. Source:
// DI-sokor.
func (app *App) ConsumeBrowserHandoff(documentID string, participantID string, token string) (RemoteSession, error) {
	if err := validateDocumentID(documentID); err != nil {
		return RemoteSession{}, fmt.Errorf("browser handoff denied")
	}
	if err := validateParticipantID(participantID); err != nil || token == "" {
		return RemoteSession{}, fmt.Errorf("browser handoff denied")
	}
	digest := sha256.Sum256([]byte(token))
	record, err := app.documentLifecycle.consumeBrowserHandoff(hex.EncodeToString(digest[:]), documentID, participantID, time.Now().UTC())
	if err != nil {
		return RemoteSession{}, err
	}
	session, err := app.issueRemoteSession(documentID, participantID, browserHandoffSessionTTL, record.View)
	if err != nil {
		return RemoteSession{}, err
	}
	session.DisplayName = record.DisplayName
	return session, nil
}

func normalizeBrowserDisplayName(displayName string) string {
	displayName = strings.Map(func(character rune) rune {
		if unicode.IsControl(character) {
			return ' '
		}
		return character
	}, displayName)
	characters := []rune(strings.TrimSpace(displayName))
	if len(characters) > 80 {
		return strings.TrimSpace(string(characters[:80]))
	}
	return string(characters)
}

// IssueDocumentLifecycleSession issues the narrow short-lived capabilities a
// Datatracker-authorized caller needs to create live documents and freeze
// review snapshots. The bootstrap secret is used only to obtain these tokens;
// it is never accepted by the steady-state lifecycle endpoints. Source: DI-gofup.
func (app *App) IssueDocumentLifecycleSession(participantID string) (RemoteSession, error) {
	if !app.RemoteAccessEnabled() {
		return RemoteSession{}, fmt.Errorf("remote mutation bootstrap is disabled")
	}
	if err := validateParticipantID(participantID); err != nil {
		return RemoteSession{}, err
	}
	createToken, claims, err := issueMutationCapability(app.identity, participantID, documentLifecycleCapabilityID, app.metadataPCID.String(), "create", mutationCapabilityTTL)
	if err != nil {
		return RemoteSession{}, err
	}
	snapshotToken, _, err := issueMutationCapability(app.identity, participantID, "*", app.metadataPCID.String(), "snapshot", mutationCapabilityTTL)
	if err != nil {
		return RemoteSession{}, err
	}
	readToken, _, err := issueMutationCapability(app.identity, participantID, "*", app.metadataPCID.String(), "read", mutationCapabilityTTL)
	if err != nil {
		return RemoteSession{}, err
	}
	return RemoteSession{
		DocumentID:    documentLifecycleCapabilityID,
		ParticipantID: participantID,
		ExpiresAt:     claims.ExpiresAt.UTC().Format(time.RFC3339),
		Capabilities: map[string]string{
			"document_create": createToken,
			"snapshot":        snapshotToken,
			"document_read":   readToken,
		},
	}, nil
}
