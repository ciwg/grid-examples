package service_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/service"
)

func TestServerRejectsRemoteSyncMutation(t *testing.T) {
	t.Parallel()
	server := newTestServer(t)

	request := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/sync", bytes.NewBufferString(`{"participant_id":"browser-a","recipient_id":"","message_base64":"AQID","embodiment":"browser"}`))
	request.RemoteAddr = "198.51.100.20:4123"
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusForbidden {
		t.Fatalf("unexpected status: got %d want %d", response.Code, http.StatusForbidden)
	}
}

func TestServerRejectsRemoteWebRTCOfferWithoutCapability(t *testing.T) {
	t.Parallel()
	server := newTestServer(t)
	request := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/webrtc-offer", bytes.NewBufferString(`{"channel":"sync","offer":{}}`))
	request.RemoteAddr = "198.51.100.20:4123"
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusForbidden {
		t.Fatalf("unexpected status: got %d want %d", response.Code, http.StatusForbidden)
	}
}

func TestServerRejectsRemoteRestoreWithoutDedicatedCapability(t *testing.T) {
	t.Parallel()
	server := newTestServer(t)
	request := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/restore-published-version", bytes.NewBufferString(`{"participant_id":"browser-a","source_manifest_cid":"bafymissing","live_change_base64":"AQID","embodiment":"browser"}`))
	request.RemoteAddr = "198.51.100.20:4123"
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("unexpected status: got %d want %d", response.Code, http.StatusForbidden)
	}
}

func TestServerRecordsRemoteAdmissionDenialWithoutAcceptedMessage(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "relay")
	app, err := service.NewApp(root, service.AppOptions{RemoteAccessToken: "ex3-demo-access"})
	if err != nil {
		t.Fatalf("new app: %v", err)
	}
	server := service.NewServer(app)
	request := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/sync", bytes.NewBufferString(`{"participant_id":"browser-a","recipient_id":"","message_base64":"AQID","embodiment":"browser"}`))
	request.RemoteAddr = "198.51.100.20:4123"
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusForbidden {
		t.Fatalf("unexpected status: got %d want %d", response.Code, http.StatusForbidden)
	}
	diagnostics, err := os.ReadFile(filepath.Join(root, "admission-diagnostics.jsonl"))
	if err != nil {
		t.Fatalf("read admission diagnostics: %v", err)
	}
	if !strings.Contains(string(diagnostics), `"transport":"http"`) || strings.Contains(string(diagnostics), "ex3-demo-access") {
		t.Fatalf("admission diagnostics = %s", diagnostics)
	}
	messages, _ := app.PeerMessagesSince(0, 8)
	if len(messages) != 0 {
		t.Fatalf("admission denial entered peer feed: %d messages", len(messages))
	}
}

func TestServerDisablesCachingForIndex(t *testing.T) {
	t.Parallel()
	server := newTestServer(t)

	request := httptest.NewRequest(http.MethodGet, "/", nil)
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status: got %d want %d", response.Code, http.StatusOK)
	}
	assertHeaderEquals(t, response, "Cache-Control", "no-store, max-age=0")
	assertHeaderEquals(t, response, "Pragma", "no-cache")
	assertHeaderEquals(t, response, "Expires", "0")
}

func TestServerDisablesCachingForAppJS(t *testing.T) {
	t.Parallel()
	server := newTestServer(t)

	request := httptest.NewRequest(http.MethodGet, "/app.js", nil)
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status: got %d want %d", response.Code, http.StatusOK)
	}
	assertHeaderEquals(t, response, "Cache-Control", "no-store, max-age=0")
	assertHeaderEquals(t, response, "Pragma", "no-cache")
	assertHeaderEquals(t, response, "Expires", "0")
}

func TestServerReturnsDocumentTrace(t *testing.T) {
	t.Parallel()
	server := newTestServer(t)

	syncRequest := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/sync", bytes.NewBufferString(`{"participant_id":"browser-a","recipient_id":"","message_base64":"AQID","embodiment":"browser"}`))
	syncRequest.RemoteAddr = "127.0.0.1:4123"
	syncResponse := httptest.NewRecorder()
	server.Handler().ServeHTTP(syncResponse, syncRequest)
	if syncResponse.Code != http.StatusOK {
		t.Fatalf("unexpected sync status: got %d want %d body=%s", syncResponse.Code, http.StatusOK, syncResponse.Body.String())
	}

	awarenessRequest := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/awareness", bytes.NewBufferString(`{"participant_id":"browser-a","cursor":7,"head":9,"typing":true,"display_name":"Alice","color":"#1d6fd6","embodiment":"browser"}`))
	awarenessRequest.RemoteAddr = "127.0.0.1:4123"
	awarenessResponse := httptest.NewRecorder()
	server.Handler().ServeHTTP(awarenessResponse, awarenessRequest)
	if awarenessResponse.Code != http.StatusOK {
		t.Fatalf("unexpected awareness status: got %d want %d body=%s", awarenessResponse.Code, http.StatusOK, awarenessResponse.Body.String())
	}

	traceRequest := httptest.NewRequest(http.MethodGet, "/api/local/documents/demo/trace?limit=8", nil)
	traceResponse := httptest.NewRecorder()
	server.Handler().ServeHTTP(traceResponse, traceRequest)

	if traceResponse.Code != http.StatusOK {
		t.Fatalf("unexpected trace status: got %d want %d body=%s", traceResponse.Code, http.StatusOK, traceResponse.Body.String())
	}
	assertBodyContains(t, traceResponse.Body.String(), `"protocol":"live-document"`)
	assertBodyContains(t, traceResponse.Body.String(), `"protocol":"live-awareness"`)
	assertBodyContains(t, traceResponse.Body.String(), `"participant_id":"browser-a"`)
	assertBodyContains(t, traceResponse.Body.String(), `"cursor":7`)
}

func TestServerAllowsLoopbackSyncMutation(t *testing.T) {
	t.Parallel()
	server := newTestServer(t)

	request := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/sync", bytes.NewBufferString(`{"participant_id":"browser-a","recipient_id":"","message_base64":"AQID","embodiment":"browser"}`))
	request.RemoteAddr = "127.0.0.1:4123"
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status: got %d want %d body=%s", response.Code, http.StatusOK, response.Body.String())
	}
}

func TestServerStoresLoopbackSnapshot(t *testing.T) {
	t.Parallel()
	server := newTestServer(t)

	request := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/snapshot", bytes.NewBufferString(`{"participant_id":"browser-a","text_base64":"I0xpdmUgRGVtbyBTY3JpcHQ=","replica_base64":"CQgHBg=="}`))
	request.RemoteAddr = "127.0.0.1:4123"
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status: got %d want %d body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	assertBodyContains(t, response.Body.String(), `"snapshot_present":true`)
	assertBodyContains(t, response.Body.String(), `"text_base64":"I0xpdmUgRGVtbyBTY3JpcHQ="`)
}

func TestCheckedSnapshotCursor(t *testing.T) {
	root := t.TempDir()
	app, err := service.NewApp(root, service.AppOptions{RemoteAccessToken: "ex3-demo-access"})
	if err != nil {
		t.Fatal(err)
	}
	handler := service.NewServer(app).Handler()
	post := func(t *testing.T, body, address, token string, want int) {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/snapshot", strings.NewReader(body))
		request.RemoteAddr = address
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != want {
			t.Fatalf("status=%d want=%d: %s", response.Code, want, response.Body.String())
		}
	}
	const local = "127.0.0.1:4123"
	const remote = "198.51.100.20:4123"
	const first = `{"participant_id":"browser-a","text_base64":"YQ==","replica_base64":"AQID"`
	const second = `{"participant_id":"browser-a","text_base64":"Yg==","replica_base64":"BAUG"`
	post(t, first+`,"applied_cursor":0}`, local, "", http.StatusOK)
	if state := app.State("demo"); !state.SnapshotPresent || state.SnapshotOffset != 0 {
		t.Fatalf("explicit zero not saved: %+v", state)
	}
	t.Run("malformed_or_future", func(t *testing.T) {
		for _, cursor := range []string{"null", `"0"`, "-1", "1.5", "1e0", "18446744073709551616", "1"} {
			post(t, first+`,"applied_cursor":`+cursor+`}`, local, "", http.StatusBadRequest)
		}
	})
	t.Run("authorization", func(t *testing.T) {
		post(t, first+`,"applied_cursor":1}`, remote, "", http.StatusForbidden)
		request := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/session", strings.NewReader(`{"participant_id":"browser-a"}`))
		request.RemoteAddr = remote
		request.Header.Set("X-Grid-Access-Token", "ex3-demo-access")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		var session struct{ Capabilities map[string]string }
		if err := json.Unmarshal(response.Body.Bytes(), &session); err != nil || response.Code != http.StatusOK || session.Capabilities["sync"] == "" {
			t.Fatalf("issue scoped session: status=%d err=%v", response.Code, err)
		}
		wrongParticipant := strings.Replace(first, "browser-a", "browser-b", 1)
		post(t, wrongParticipant+`,"applied_cursor":0}`, remote, session.Capabilities["sync"], http.StatusForbidden)
		post(t, first+`,"applied_cursor":0}`, remote, session.Capabilities["sync"], http.StatusOK)
	})
	t.Run("identical_and_conflicting_same_cursor", func(t *testing.T) {
		post(t, first+`,"applied_cursor":0}`, local, "", http.StatusOK)
		for _, body := range []string{
			strings.Replace(first, "YQ==", "Yg==", 1),
			strings.Replace(first, "AQID", "BAUG", 1),
		} {
			post(t, body+`,"applied_cursor":0}`, local, "", http.StatusConflict)
		}
	})
	record, err := app.PostSync("demo", "fictional-author", "", "AQID", "browser", "", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Run("inclusive_conflict_preserves_snapshot", func(t *testing.T) {
		// Include a document record exactly on a proposed advancing cursor.
		boundary, err := app.PostSync("demo", "fictional-author", "", "BAUG", "browser", "", "")
		if err != nil {
			t.Fatal(err)
		}
		if boundary.Offset <= record.Offset || boundary.Offset == 0 {
			t.Fatalf("invalid test boundary: %d", boundary.Offset)
		}
		path := filepath.Join(root, "document-lifecycle.json")
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		post(t, second+fmt.Sprintf(`,"applied_cursor":%d}`, boundary.Offset), local, "", http.StatusConflict)
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		state := app.State("demo")
		if !bytes.Equal(after, before) || state.SnapshotOffset != 0 || state.TextBase64 != "YQ==" || state.ReplicaBase64 != "AQID" {
			t.Fatalf("conflict changed the prior snapshot: %+v", state)
		}
	})
	appliedCursor := app.State("demo").NextOffset
	t.Run("unrelated_log_gaps", func(t *testing.T) {
		if _, err := app.PostSync("other-doc", "fictional-author", "", "AQID", "browser", "", ""); err != nil {
			t.Fatal(err)
		}
		if app.State("demo").NextOffset <= appliedCursor {
			t.Fatal("other document did not advance global head")
		}
		post(t, second+fmt.Sprintf(`,"applied_cursor":%d}`, appliedCursor), local, "", http.StatusOK)
		if state := app.State("demo"); state.SnapshotOffset != appliedCursor || state.TextBase64 != "Yg==" || state.ReplicaBase64 != "BAUG" {
			t.Fatalf("did not store the submitted pair: %+v", state)
		}
	})
	t.Run("snapshot_regression", func(t *testing.T) {
		post(t, first+`,"applied_cursor":0}`, local, "", http.StatusConflict)
		if state := app.State("demo"); state.SnapshotOffset != appliedCursor || state.TextBase64 != "Yg==" {
			t.Fatalf("snapshot regressed: %+v", state)
		}
	})
	t.Run("legacy_request", func(t *testing.T) {
		post(t, second+`}`, local, "", http.StatusOK)
		if state := app.State("demo"); state.SnapshotOffset != state.NextOffset || state.SnapshotOffset <= appliedCursor {
			t.Fatalf("omitted cursor did not use the legacy head: %+v", state)
		}
	})
}

func TestServerIssuesRemoteSessionWithBootstrapToken(t *testing.T) {
	t.Parallel()
	server := newTestServerWithOptions(t, service.AppOptions{RemoteAccessToken: "ex3-demo-access"})

	request := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/session", bytes.NewBufferString(`{"participant_id":"browser-a"}`))
	request.RemoteAddr = "198.51.100.20:4123"
	request.Header.Set("X-Grid-Access-Token", "ex3-demo-access")
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status: got %d want %d body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	assertBodyContains(t, response.Body.String(), `"participant_id":"browser-a"`)
	assertBodyContains(t, response.Body.String(), `"sync":"`)
	assertBodyContains(t, response.Body.String(), `"awareness":"`)
}

func TestServerIssuesRemoteSessionWithBootstrapQueryToken(t *testing.T) {
	t.Parallel()
	server := newTestServerWithOptions(t, service.AppOptions{RemoteAccessToken: "ex3-demo-access"})

	request := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/session?access_token=ex3-demo-access", bytes.NewBufferString(`{"participant_id":"browser-a"}`))
	request.RemoteAddr = "198.51.100.20:4123"
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status: got %d want %d body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	assertBodyContains(t, response.Body.String(), `"participant_id":"browser-a"`)
}

func TestServerAllowsRemoteSyncMutationWithCapability(t *testing.T) {
	t.Parallel()
	server := newTestServerWithOptions(t, service.AppOptions{RemoteAccessToken: "ex3-demo-access"})

	sessionRequest := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/session", bytes.NewBufferString(`{"participant_id":"browser-a"}`))
	sessionRequest.RemoteAddr = "198.51.100.20:4123"
	sessionRequest.Header.Set("X-Grid-Access-Token", "ex3-demo-access")
	sessionResponse := httptest.NewRecorder()
	server.Handler().ServeHTTP(sessionResponse, sessionRequest)
	if sessionResponse.Code != http.StatusOK {
		t.Fatalf("unexpected session status: got %d want %d body=%s", sessionResponse.Code, http.StatusOK, sessionResponse.Body.String())
	}
	var sessionPayload struct {
		Capabilities map[string]string `json:"capabilities"`
	}
	if err := json.Unmarshal(sessionResponse.Body.Bytes(), &sessionPayload); err != nil {
		t.Fatalf("decode session payload: %v", err)
	}

	request := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/sync", bytes.NewBufferString(`{"participant_id":"browser-a","recipient_id":"","message_base64":"AQID","embodiment":"browser"}`))
	request.RemoteAddr = "198.51.100.20:4123"
	request.Header.Set("Authorization", "Bearer "+sessionPayload.Capabilities["sync"])
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status: got %d want %d body=%s", response.Code, http.StatusOK, response.Body.String())
	}
}

func TestServerRejectsRemoteSyncSocketUpgrade(t *testing.T) {
	t.Parallel()
	server := newTestServer(t)

	request := httptest.NewRequest(http.MethodGet, "/api/local/documents/demo/sync-socket?since=0", nil)
	request.RemoteAddr = "198.51.100.20:4123"
	request.Header.Set("Connection", "Upgrade")
	request.Header.Set("Upgrade", "websocket")
	request.Header.Set("Sec-WebSocket-Version", "13")
	request.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code == http.StatusForbidden {
		t.Fatalf("unexpected status: got %d want non-%d", response.Code, http.StatusForbidden)
	}
}

func TestServerRejectsMissingParticipantID(t *testing.T) {
	t.Parallel()
	server := newTestServer(t)

	request := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/awareness", bytes.NewBufferString(`{"participant_id":"","cursor":0,"head":0,"typing":false,"display_name":"Alice","color":"#1d6fd6","embodiment":"browser"}`))
	request.RemoteAddr = "127.0.0.1:4123"
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("unexpected status: got %d want %d", response.Code, http.StatusBadRequest)
	}
}

func TestServerRejectsRemotePublishMutation(t *testing.T) {
	t.Parallel()
	server := newTestServer(t)

	request := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/publish", bytes.NewBufferString(`{
		"participant_id":"browser-a",
		"source_kind":"current",
		"title":"Demo exchange",
		"text_base64":"IyBkZW1vCgpoZWxsbw==",
		"replica_base64":"CQgHBg==",
		"embodiment":"browser"
	}`))
	request.RemoteAddr = "198.51.100.20:4123"
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusForbidden {
		t.Fatalf("unexpected status: got %d want %d", response.Code, http.StatusForbidden)
	}
}

func TestServerPublishedListStartsEmpty(t *testing.T) {
	t.Parallel()
	server := newTestServer(t)

	request := httptest.NewRequest(http.MethodGet, "/api/local/documents/demo/published", nil)
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status: got %d want %d", response.Code, http.StatusOK)
	}
	assertBodyContains(t, response.Body.String(), `"published":[]`)
}

func TestServerRejectsInvalidPublishBase64(t *testing.T) {
	t.Parallel()
	server := newTestServer(t)

	request := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/publish", bytes.NewBufferString(`{
		"participant_id":"browser-a",
		"source_kind":"current",
		"title":"Demo exchange",
		"text_base64":"%%%bad%%%",
		"replica_base64":"CQgHBg==",
		"embodiment":"browser"
	}`))
	request.RemoteAddr = "127.0.0.1:4123"
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("unexpected status: got %d want %d body=%s", response.Code, http.StatusBadRequest, response.Body.String())
	}
}

func TestServerRejectsPublishWithoutTitle(t *testing.T) {
	t.Parallel()
	server := newTestServer(t)

	request := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/publish", bytes.NewBufferString(`{
		"participant_id":"browser-a",
		"source_kind":"current",
		"title":"",
		"text_base64":"IyBkZW1vCgpoZWxsbw==",
		"replica_base64":"CQgHBg==",
		"embodiment":"browser"
	}`))
	request.RemoteAddr = "127.0.0.1:4123"
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("unexpected status: got %d want %d body=%s", response.Code, http.StatusBadRequest, response.Body.String())
	}
}

func TestServerPublishesAndResolvesExchangeManifest(t *testing.T) {
	t.Parallel()
	server := newTestServer(t)

	request := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/publish", bytes.NewBufferString(`{
		"participant_id":"browser-a",
		"source_kind":"current",
		"title":"Demo exchange",
		"summary":"Phase 4 smoke",
		"text_base64":"IyBkZW1vCgpoZWxsbw==",
		"replica_base64":"CQgHBg==",
		"embodiment":"browser"
	}`))
	request.RemoteAddr = "127.0.0.1:4123"
	request.Host = "127.0.0.1:7017"
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("unexpected publish status: got %d want %d body=%s", response.Code, http.StatusOK, response.Body.String())
	}

	var publishPayload map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &publishPayload); err != nil {
		t.Fatalf("decode publish payload: %v", err)
	}
	manifestURL, ok := publishPayload["manifest_url"].(string)
	if !ok || manifestURL == "" {
		t.Fatalf("missing manifest url in publish payload: %#v", publishPayload)
	}
	if manifestURL != "http://127.0.0.1:7017/api/published/"+manifestURL[strings.LastIndex(manifestURL, "/")+1:] {
		t.Fatalf("unexpected manifest url %q", manifestURL)
	}

	listRequest := httptest.NewRequest(http.MethodGet, "/api/local/documents/demo/published", nil)
	listResponse := httptest.NewRecorder()
	server.Handler().ServeHTTP(listResponse, listRequest)
	if listResponse.Code != http.StatusOK {
		t.Fatalf("unexpected published list status: got %d want %d body=%s", listResponse.Code, http.StatusOK, listResponse.Body.String())
	}

	resolveRequest := httptest.NewRequest(http.MethodGet, "/api/published/"+manifestURL[strings.LastIndex(manifestURL, "/")+1:], nil)
	resolveResponse := httptest.NewRecorder()
	server.Handler().ServeHTTP(resolveResponse, resolveRequest)
	if resolveResponse.Code != http.StatusOK {
		t.Fatalf("unexpected resolve status: got %d want %d body=%s", resolveResponse.Code, http.StatusOK, resolveResponse.Body.String())
	}

	var resolvedPayload map[string]any
	if err := json.Unmarshal(resolveResponse.Body.Bytes(), &resolvedPayload); err != nil {
		t.Fatalf("decode resolved payload: %v", err)
	}
	if got, _ := resolvedPayload["text_base64"].(string); got != "IyBkZW1vCgpoZWxsbw==" {
		t.Fatalf("resolved text base64 mismatch: got %q", got)
	}
}

func TestServerUsesForwardedProtoForManifestURL(t *testing.T) {
	t.Parallel()
	server := newTestServer(t)

	request := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/publish", bytes.NewBufferString(`{
		"participant_id":"browser-a",
		"source_kind":"current",
		"source_version_id":"live",
		"source_version_name":"Live",
		"title":"Demo publish",
		"summary":"Summary",
		"text_base64":"IyBkZW1vCgpoZWxsbw==",
		"replica_base64":"CQgHBg==",
		"embodiment":"browser"
	}`))
	request.RemoteAddr = "127.0.0.1:4123"
	request.Host = "demo.example"
	request.Header.Set("X-Forwarded-Proto", "https")
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("unexpected publish status: got %d want %d body=%s", response.Code, http.StatusOK, response.Body.String())
	}

	var publishPayload map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &publishPayload); err != nil {
		t.Fatalf("decode publish payload: %v", err)
	}
	manifestURL, ok := publishPayload["manifest_url"].(string)
	if !ok {
		t.Fatalf("missing manifest url in publish payload: %#v", publishPayload)
	}
	if manifestURL != "https://demo.example/api/published/"+manifestURL[strings.LastIndex(manifestURL, "/")+1:] {
		t.Fatalf("unexpected manifest url %q", manifestURL)
	}
}

func TestServerRejectsRemoteMetadataMutation(t *testing.T) {
	t.Parallel()
	server := newTestServer(t)

	request := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/metadata", bytes.NewBufferString(`{
		"participant_id":"browser-a",
		"title":"Demo title",
		"description":"Description",
		"summary":"Summary",
		"tags":["grid"],
		"collections":["team"],
		"favorite":true,
		"archived":false,
		"embodiment":"browser"
	}`))
	request.RemoteAddr = "198.51.100.20:4123"
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusForbidden {
		t.Fatalf("unexpected status: got %d want %d", response.Code, http.StatusForbidden)
	}
}

func TestServerStoresAndReadsMetadata(t *testing.T) {
	t.Parallel()
	server := newTestServer(t)

	request := httptest.NewRequest(http.MethodPost, "/api/local/documents/demo/metadata", bytes.NewBufferString(`{
		"participant_id":"browser-a",
		"title":"Demo title",
		"description":"Description",
		"summary":"Summary",
		"tags":["grid","docs"],
		"collections":["team"],
		"favorite":true,
		"archived":false,
		"embodiment":"browser"
	}`))
	request.RemoteAddr = "127.0.0.1:4123"
	response := httptest.NewRecorder()

	server.Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("unexpected metadata post status: got %d want %d body=%s", response.Code, http.StatusOK, response.Body.String())
	}

	getRequest := httptest.NewRequest(http.MethodGet, "/api/local/documents/demo/metadata", nil)
	getResponse := httptest.NewRecorder()
	server.Handler().ServeHTTP(getResponse, getRequest)

	if getResponse.Code != http.StatusOK {
		t.Fatalf("unexpected metadata get status: got %d want %d body=%s", getResponse.Code, http.StatusOK, getResponse.Body.String())
	}
	assertBodyContains(t, getResponse.Body.String(), `"title":"Demo title"`)
	assertBodyContains(t, getResponse.Body.String(), `"favorite":true`)
}

func TestServerSearchesMetadata(t *testing.T) {
	t.Parallel()
	server := newTestServer(t)

	post := func(documentID string, body string) {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, "/api/local/documents/"+documentID+"/metadata", bytes.NewBufferString(body))
		request.RemoteAddr = "127.0.0.1:4123"
		response := httptest.NewRecorder()
		server.Handler().ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("unexpected metadata post status for %s: got %d want %d body=%s", documentID, response.Code, http.StatusOK, response.Body.String())
		}
	}

	post("demo", `{
		"participant_id":"browser-a",
		"title":"Demo title",
		"description":"Description",
		"summary":"Summary",
		"tags":["grid"],
		"collections":["team"],
		"favorite":true,
		"archived":false,
		"embodiment":"browser"
	}`)
	post("archive", `{
		"participant_id":"browser-b",
		"title":"Archive title",
		"description":"Description",
		"summary":"Summary",
		"tags":["grid"],
		"collections":["team"],
		"favorite":false,
		"archived":true,
		"embodiment":"browser"
	}`)

	request := httptest.NewRequest(http.MethodGet, "/api/local/metadata/search?q=grid", nil)
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("unexpected metadata search status: got %d want %d body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	assertBodyContains(t, response.Body.String(), `"document_id":"demo"`)
	if strings.Contains(response.Body.String(), `"document_id":"archive"`) {
		t.Fatalf("archived metadata unexpectedly returned without include_archived=true: %s", response.Body.String())
	}

	withArchived := httptest.NewRequest(http.MethodGet, "/api/local/metadata/search?q=grid&include_archived=true", nil)
	withArchivedResponse := httptest.NewRecorder()
	server.Handler().ServeHTTP(withArchivedResponse, withArchived)
	if withArchivedResponse.Code != http.StatusOK {
		t.Fatalf("unexpected metadata search include_archived status: got %d want %d body=%s", withArchivedResponse.Code, http.StatusOK, withArchivedResponse.Body.String())
	}
	assertBodyContains(t, withArchivedResponse.Body.String(), `"document_id":"archive"`)
}

func newTestServer(t *testing.T) *service.Server {
	return newTestServerWithOptions(t, service.AppOptions{})
}

func newTestServerWithOptions(t *testing.T, options service.AppOptions) *service.Server {
	t.Helper()
	app, err := service.NewApp(filepath.Join(t.TempDir(), "relay"), options)
	if err != nil {
		t.Fatalf("new app: %v", err)
	}
	return service.NewServer(app)
}

func assertBodyContains(t *testing.T, body string, want string) {
	t.Helper()
	if !strings.Contains(body, want) {
		t.Fatalf("response body %q does not contain %q", body, want)
	}
}

func assertHeaderEquals(t *testing.T, response *httptest.ResponseRecorder, key string, want string) {
	t.Helper()
	if got := response.Header().Get(key); got != want {
		t.Fatalf("header %s mismatch: got %q want %q", key, got, want)
	}
}
