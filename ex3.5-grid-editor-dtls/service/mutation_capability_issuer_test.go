package service

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestServerRejectsCapabilityIssuedByDifferentRelay(t *testing.T) {
	receiver, err := NewApp(filepath.Join(t.TempDir(), "receiver"), AppOptions{RemoteAccessToken: "receiver-bootstrap"})
	if err != nil {
		t.Fatalf("new receiving relay: %v", err)
	}
	otherRelay, err := NewApp(filepath.Join(t.TempDir(), "other"), AppOptions{RemoteAccessToken: "other-bootstrap"})
	if err != nil {
		t.Fatalf("new other relay: %v", err)
	}
	token, _, err := issueMutationCapability(otherRelay.identity, "browser-a", "demo", receiver.documentPCID.String(), "mutate", mutationCapabilityTTL)
	if err != nil {
		t.Fatalf("issue other-relay capability: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/sync", bytes.NewBufferString(`{"participant_id":"browser-a","recipient_id":"","message_base64":"AQID","embodiment":"browser"}`))
	request.RemoteAddr = "198.51.100.40:7000"
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	NewServer(receiver).Handler().ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("foreign issuer status=%d, want %d body=%s", response.Code, http.StatusForbidden, response.Body.String())
	}
}
