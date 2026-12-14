package service

import (
	"fmt"
	"time"
)

const mutationCapabilityTTL = 30 * time.Minute
const documentLifecycleCapabilityID = "document-lifecycle"

type AppOptions struct {
	RemoteAccessToken   string
	DocumentInitializer DocumentInitializer
}

type RemoteSession struct {
	DocumentID    string            `json:"document_id"`
	ParticipantID string            `json:"participant_id"`
	ExpiresAt     string            `json:"expires_at"`
	Capabilities  map[string]string `json:"capabilities"`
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
	// Intent: Keep remote bootstrap local and provisional while issuing
	// short-lived capabilities with exact profile audiences, including the
	// dedicated restore promise. Source: DI-povip; DI-nihiz
	syncToken, claims, err := issueMutationCapability(app.identity, participantID, documentID, app.documentPCID.String(), "mutate", mutationCapabilityTTL)
	if err != nil {
		return RemoteSession{}, err
	}
	awarenessToken, _, err := issueMutationCapability(app.identity, participantID, documentID, app.awarenessPCID.String(), "mutate", mutationCapabilityTTL)
	if err != nil {
		return RemoteSession{}, err
	}
	metadataToken, _, err := issueMutationCapability(app.identity, participantID, documentID, app.metadataPCID.String(), "mutate", mutationCapabilityTTL)
	if err != nil {
		return RemoteSession{}, err
	}
	publishToken, _, err := issueMutationCapability(app.identity, participantID, documentID, app.publishPCID.String(), "mutate", mutationCapabilityTTL)
	if err != nil {
		return RemoteSession{}, err
	}
	restoreToken, _, err := issueMutationCapability(app.identity, participantID, documentID, app.restorePCID.String(), "mutate", mutationCapabilityTTL)
	if err != nil {
		return RemoteSession{}, err
	}
	return RemoteSession{
		DocumentID:    documentID,
		ParticipantID: participantID,
		ExpiresAt:     claims.ExpiresAt.UTC().Format(time.RFC3339),
		Capabilities: map[string]string{
			"sync":      syncToken,
			"awareness": awarenessToken,
			"metadata":  metadataToken,
			"publish":   publishToken,
			"restore":   restoreToken,
		},
	}, nil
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
