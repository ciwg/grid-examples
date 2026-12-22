package service_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/service"
)

const browserHandoffBootstrap = "datatracker-bootstrap-secret"

type browserHandoffResult struct {
	DocumentID    string `json:"document_id"`
	ParticipantID string `json:"participant_id"`
	ExpiresAt     string `json:"expires_at"`
	HandoffURL    string `json:"handoff_url"`
}

func TestBrowserHandoffIsOneTimeBoundAndDocumentScoped(t *testing.T) {
	root := t.TempDir()
	app, err := service.NewApp(root, service.AppOptions{
		RemoteAccessToken:   browserHandoffBootstrap,
		DocumentInitializer: service.NewNodeDocumentInitializer("node", filepath.Join("..", "cmd", "grid-nvim-sidecar", "src", "document-initializer.mjs")),
	})
	if err != nil {
		t.Fatalf("new app: %v", err)
	}
	first := createHandoffDocument(t, app, "First minutes")
	second := createHandoffDocument(t, app, "Second minutes")
	handler := service.NewServer(app).Handler()
	queryBootstrap := httptest.NewRequest(http.MethodPost, "http://editor.example/api/browser-handoffs?access_token="+browserHandoffBootstrap, bytes.NewBufferString(`{"document_id":"`+first.DocumentID+`","participant_id":"datatracker-alice"}`))
	queryBootstrap.RemoteAddr = "198.51.100.40:7000"
	queryBootstrap.Header.Set("Content-Type", "application/json")
	queryBootstrapResponse := httptest.NewRecorder()
	handler.ServeHTTP(queryBootstrapResponse, queryBootstrap)
	if queryBootstrapResponse.Code != http.StatusForbidden {
		t.Fatalf("query bootstrap unexpectedly created a browser handoff: status=%d body=%s", queryBootstrapResponse.Code, queryBootstrapResponse.Body.String())
	}

	handoff := createBrowserHandoff(t, handler, first.DocumentID, "datatracker-alice", 0)
	assertNoBootstrapLeak(t, root, handler, handoff, browserHandoffBootstrap)
	session := consumeBrowserHandoff(t, handler, first.DocumentID, "datatracker-alice", handoff.HandoffURL, http.StatusOK)
	if session.Capabilities["sync"] == "" || session.DocumentID != first.DocumentID || session.ParticipantID != "datatracker-alice" {
		t.Fatalf("handoff session is incomplete or unbound: %#v", session)
	}
	if session.DisplayName != "" {
		t.Fatalf("handoff without a profile name returned %q", session.DisplayName)
	}
	consumeBrowserHandoff(t, handler, first.DocumentID, "datatracker-alice", handoff.HandoffURL, http.StatusForbidden)

	wrongDocument := createBrowserHandoff(t, handler, first.DocumentID, "datatracker-alice", 0)
	consumeBrowserHandoff(t, handler, second.DocumentID, "datatracker-alice", wrongDocument.HandoffURL, http.StatusForbidden)
	consumeBrowserHandoff(t, handler, first.DocumentID, "datatracker-alice", wrongDocument.HandoffURL, http.StatusOK)

	wrongParticipant := createBrowserHandoff(t, handler, first.DocumentID, "datatracker-alice", 0)
	consumeBrowserHandoff(t, handler, first.DocumentID, "datatracker-bob", wrongParticipant.HandoffURL, http.StatusForbidden)
	consumeBrowserHandoff(t, handler, first.DocumentID, "datatracker-alice", wrongParticipant.HandoffURL, http.StatusOK)

	expired := createBrowserHandoff(t, handler, first.DocumentID, "datatracker-alice", 1)
	time.Sleep(1100 * time.Millisecond)
	consumeBrowserHandoff(t, handler, first.DocumentID, "datatracker-alice", expired.HandoffURL, http.StatusForbidden)

	wrongScopeRequest := httptest.NewRequest(http.MethodPost, "/api/local/documents/"+second.DocumentID+"/sync", bytes.NewBufferString(`{"participant_id":"datatracker-alice","message_base64":"AQID","embodiment":"browser"}`))
	wrongScopeRequest.RemoteAddr = "198.51.100.40:7010"
	wrongScopeRequest.Header.Set("Content-Type", "application/json")
	wrongScopeRequest.Header.Set("Authorization", "Bearer "+session.Capabilities["sync"])
	wrongScopeResponse := httptest.NewRecorder()
	handler.ServeHTTP(wrongScopeResponse, wrongScopeRequest)
	if wrongScopeResponse.Code != http.StatusForbidden {
		t.Fatalf("cross-document browser session status=%d body=%s", wrongScopeResponse.Code, wrongScopeResponse.Body.String())
	}

	rightScopeRequest := httptest.NewRequest(http.MethodPost, "/api/local/documents/"+first.DocumentID+"/sync", bytes.NewBufferString(`{"participant_id":"datatracker-alice","message_base64":"AQID","embodiment":"browser"}`))
	rightScopeRequest.RemoteAddr = "198.51.100.40:7010"
	rightScopeRequest.Header.Set("Content-Type", "application/json")
	rightScopeRequest.Header.Set("Authorization", "Bearer "+session.Capabilities["sync"])
	rightScopeResponse := httptest.NewRecorder()
	handler.ServeHTTP(rightScopeResponse, rightScopeRequest)
	if rightScopeResponse.Code == http.StatusForbidden {
		t.Fatalf("intended document rejected scoped browser session: %s", rightScopeResponse.Body.String())
	}
	if strings.Contains(rightScopeResponse.Body.String(), browserHandoffBootstrap) {
		t.Fatalf("scoped response leaked bootstrap credential: %s", rightScopeResponse.Body.String())
	}

	persisted := createBrowserHandoff(t, handler, first.DocumentID, "datatracker-alice", 0)
	reopened, err := service.NewApp(root, service.AppOptions{
		RemoteAccessToken:   browserHandoffBootstrap,
		DocumentInitializer: service.NewNodeDocumentInitializer("node", filepath.Join("..", "cmd", "grid-nvim-sidecar", "src", "document-initializer.mjs")),
	})
	if err != nil {
		t.Fatalf("restart app with pending handoff: %v", err)
	}
	reopenedHandler := service.NewServer(reopened).Handler()
	consumeBrowserHandoff(t, reopenedHandler, first.DocumentID, "datatracker-alice", persisted.HandoffURL, http.StatusOK)
	restartedAgain, err := service.NewApp(root, service.AppOptions{
		RemoteAccessToken:   browserHandoffBootstrap,
		DocumentInitializer: service.NewNodeDocumentInitializer("node", filepath.Join("..", "cmd", "grid-nvim-sidecar", "src", "document-initializer.mjs")),
	})
	if err != nil {
		t.Fatalf("restart app after handoff consume: %v", err)
	}
	consumeBrowserHandoff(t, service.NewServer(restartedAgain).Handler(), first.DocumentID, "datatracker-alice", persisted.HandoffURL, http.StatusForbidden)
	assertNoSecretsInLifecycleFiles(t, root, browserHandoffBootstrap, handoffToken(t, handoff.HandoffURL), handoffToken(t, wrongDocument.HandoffURL), handoffToken(t, wrongParticipant.HandoffURL), handoffToken(t, persisted.HandoffURL), handoffToken(t, expired.HandoffURL))
}

func TestEmbeddedBrowserHandoffProtectsDraftReads(t *testing.T) {
	// Intent: Framing permission and document access are independent. A
	// hosted draft must require its own capability even over loopback.
	// Source: DI-mukuf.
	root := t.TempDir()
	app, err := service.NewApp(root, service.AppOptions{
		RemoteAccessToken:   browserHandoffBootstrap,
		DocumentInitializer: service.NewNodeDocumentInitializer("node", filepath.Join("..", "cmd", "grid-nvim-sidecar", "src", "document-initializer.mjs")),
	})
	if err != nil {
		t.Fatal(err)
	}
	first := createHandoffDocument(t, app, "First fictional minutes")
	second := createHandoffDocument(t, app, "Second fictional minutes")
	origin := "https://datatracker.example"
	server, err := service.NewServerWithEmbedding(app, "webrtc", []string{origin})
	if err != nil {
		t.Fatal(err)
	}
	handler := server.Handler()
	frame := httptest.NewRecorder()
	handler.ServeHTTP(frame, httptest.NewRequest(http.MethodGet, "/embed", nil))
	if frame.Code != http.StatusOK || frame.Header().Get("Content-Security-Policy") != "frame-ancestors "+origin {
		t.Fatalf("compact frame status=%d frame policy=%q", frame.Code, frame.Header().Get("Content-Security-Policy"))
	}
	// Intent: Keep the Unicode profile label out of the launch and durable
	// state while returning it to the authorized editor. Source: DI-lifir.
	const displayName = "Alice Muñoz"
	payload, err := json.Marshal(map[string]string{
		"document_id": first.DocumentID, "participant_id": "datatracker-fixture-chair", "view": "embed",
		"display_name": "  " + displayName + "  ",
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "https://editor.example/api/browser-handoffs", bytes.NewReader(payload))
	request.Header.Set("X-Grid-Access-Token", browserHandoffBootstrap)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("embedded handoff status=%d", response.Code)
	}
	var handoff browserHandoffResult
	if err := json.Unmarshal(response.Body.Bytes(), &handoff); err != nil {
		t.Fatal(err)
	}
	handoffURL, err := url.Parse(handoff.HandoffURL)
	if err != nil || handoffURL.Path != "/embed" {
		t.Fatal("handoff did not select the compact view")
	}
	if handoffURL.Query().Has("display_name") || strings.Contains(response.Body.String(), displayName) {
		t.Fatal("handoff creation response included the profile name")
	}
	assertNoSecretsInLifecycleFiles(t, root, displayName)
	session := consumeBrowserHandoff(t, handler, first.DocumentID, "datatracker-fixture-chair", handoff.HandoffURL, http.StatusOK)
	if session.DisplayName != displayName {
		t.Fatalf("embedded handoff profile name = %q, want %q", session.DisplayName, displayName)
	}
	assertNoSecretsInLifecycleFiles(t, root, displayName)
	if len(session.Capabilities) != 2 || session.Capabilities["sync"] == "" || session.Capabilities["awareness"] == "" {
		t.Fatal("embedded handoff returned unexpected capabilities")
	}
	for _, test := range []struct {
		name, path, capability string
		status                 int
	}{
		{"no draft permission", "/api/local/documents/" + first.DocumentID + "/state", "", http.StatusForbidden},
		{"same document", "/api/local/documents/" + first.DocumentID + "/state", session.Capabilities["sync"], http.StatusOK},
		{"wrong document", "/api/local/documents/" + second.DocumentID + "/state", session.Capabilities["sync"], http.StatusForbidden},
		{"no sync permission", "/api/local/documents/" + first.DocumentID + "/sync", "", http.StatusForbidden},
		{"no presence permission", "/api/local/documents/" + first.DocumentID + "/awareness", "", http.StatusForbidden},
		{"public relay feed", "/api/peer/messages", "", http.StatusNotFound},
	} {
		t.Run(test.name, func(t *testing.T) {
			read := httptest.NewRequest(http.MethodGet, test.path, nil)
			read.RemoteAddr = "127.0.0.1:40000"
			if test.capability != "" {
				read.Header.Set("Authorization", "Bearer "+test.capability)
			}
			result := httptest.NewRecorder()
			handler.ServeHTTP(result, read)
			if result.Code != test.status {
				t.Fatalf("read status=%d, want %d", result.Code, test.status)
			}
		})
	}
}

func createHandoffDocument(t *testing.T, app *service.App, title string) service.DocumentRecord {
	t.Helper()
	document, created, err := app.CreateDocument(service.DocumentCreateRequest{Title: title, Format: "markdown", Content: []byte("# " + title + "\n")})
	if err != nil || !created {
		t.Fatalf("create document title=%q created=%t err=%v", title, created, err)
	}
	return document
}

func createBrowserHandoff(t *testing.T, handler http.Handler, documentID string, participantID string, expiresInSecond int) browserHandoffResult {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"document_id": documentID, "participant_id": participantID, "expires_in_seconds": expiresInSecond})
	if err != nil {
		t.Fatalf("encode browser handoff request: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, "http://editor.example/api/browser-handoffs", bytes.NewReader(payload))
	request.RemoteAddr = "198.51.100.40:7000"
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Grid-Access-Token", browserHandoffBootstrap)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("create browser handoff status=%d body=%s", response.Code, response.Body.String())
	}
	var handoff browserHandoffResult
	if err := json.Unmarshal(response.Body.Bytes(), &handoff); err != nil {
		t.Fatalf("decode browser handoff response: %v", err)
	}
	if handoff.DocumentID != documentID || handoff.ParticipantID != participantID || handoff.ExpiresAt == "" || handoff.HandoffURL == "" {
		t.Fatalf("incomplete browser handoff response: %#v", handoff)
	}
	return handoff
}

func consumeBrowserHandoff(t *testing.T, handler http.Handler, documentID string, participantID string, handoffURL string, wantStatus int) service.RemoteSession {
	t.Helper()
	parsed, err := url.Parse(handoffURL)
	if err != nil {
		t.Fatalf("parse handoff URL: %v", err)
	}
	handoff := parsed.Query().Get("handoff")
	payload, err := json.Marshal(map[string]string{"handoff": handoff, "participant_id": participantID})
	if err != nil {
		t.Fatalf("encode browser consume request: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/local/documents/"+documentID+"/browser-handoff", bytes.NewReader(payload))
	request.RemoteAddr = "198.51.100.40:7000"
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != wantStatus {
		t.Fatalf("consume browser handoff document=%q participant=%q status=%d want=%d body=%s", documentID, participantID, response.Code, wantStatus, response.Body.String())
	}
	if wantStatus != http.StatusOK {
		return service.RemoteSession{}
	}
	var session service.RemoteSession
	if err := json.Unmarshal(response.Body.Bytes(), &session); err != nil {
		t.Fatalf("decode handoff session: %v", err)
	}
	return session
}

func assertNoBootstrapLeak(t *testing.T, root string, handler http.Handler, handoff browserHandoffResult, bootstrap string) {
	t.Helper()
	parsed, err := url.Parse(handoff.HandoffURL)
	if err != nil {
		t.Fatalf("parse handoff URL: %v", err)
	}
	if parsed.Query().Get("access_token") != "" || strings.Contains(handoff.HandoffURL, bootstrap) {
		t.Fatalf("browser handoff URL contains bootstrap credential: %s", handoff.HandoffURL)
	}
	indexRequest := httptest.NewRequest(http.MethodGet, "/", nil)
	indexResponse := httptest.NewRecorder()
	handler.ServeHTTP(indexResponse, indexRequest)
	if indexResponse.Code != http.StatusOK || strings.Contains(indexResponse.Body.String(), bootstrap) {
		t.Fatalf("browser HTML leaked bootstrap credential status=%d", indexResponse.Code)
	}
	assertNoSecretsInLifecycleFiles(t, root, bootstrap, handoffToken(t, handoff.HandoffURL))
}

func handoffToken(t *testing.T, handoffURL string) string {
	t.Helper()
	parsed, err := url.Parse(handoffURL)
	if err != nil {
		t.Fatalf("parse handoff URL: %v", err)
	}
	return parsed.Query().Get("handoff")
}

func assertNoSecretsInLifecycleFiles(t *testing.T, root string, secrets ...string) {
	t.Helper()
	for _, name := range []string{"document-lifecycle.json", "admission-diagnostics.jsonl", "message-log.jsonl", "observations.jsonl"} {
		contents, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for _, secret := range secrets {
			if secret != "" && strings.Contains(string(contents), secret) {
				t.Fatalf("%s leaked a credential or opaque handoff", name)
			}
		}
	}
}
