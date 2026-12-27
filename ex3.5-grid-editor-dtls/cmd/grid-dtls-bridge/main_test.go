package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBrowserProofConfigRequiresVisibleIdentityAndTarget(t *testing.T) {
	config := browserProofConfig{Timeout: 5}
	if err := config.validate(); err == nil {
		t.Fatal("validate accepted an incomplete visible-browser configuration")
	}
	config = browserProofConfig{
		URL:               "http://127.0.0.1:7025",
		DocumentID:        "demo",
		ParticipantID:     "framework-browser",
		DisplayName:       "Framework",
		Color:             "#1d6fd6",
		ArtifactDirectory: t.TempDir(),
		Timeout:           5,
	}
	if err := config.validate(); err != nil {
		t.Fatalf("validate complete configuration: %v", err)
	}
}

func TestBrowserProofConfigRequiresBothReplicaIDs(t *testing.T) {
	config := browserProofConfig{
		URL:                  "http://127.0.0.1:7025",
		DocumentID:           "demo",
		ParticipantID:        "framework-browser",
		DisplayName:          "Framework",
		Color:                "#1d6fd6",
		ArtifactDirectory:    t.TempDir(),
		Timeout:              5,
		ExpectLocalReplicaID: "current",
	}
	if err := config.validate(); err == nil {
		t.Fatal("validate accepted a local replica ID without a peer ID")
	}
	config.ExpectLocalReplicaID = ""
	config.ExpectPeerReplicaID = "older"
	if err := config.validate(); err == nil {
		t.Fatal("validate accepted a peer replica ID without a local ID")
	}
	config.ExpectLocalReplicaID = "current"
	if err := config.validate(); err != nil {
		t.Fatalf("validate complete replica pair: %v", err)
	}
}

func TestBrowserProofReadinessModeKeepsDefaultStatusGate(t *testing.T) {
	transport := browserTransportReadyExpression()
	defaultReady := browserReadyExpression()
	for _, condition := range []string{
		`document.querySelector("#editor .cm-content") !== null`,
		`window.__gridDTLSProofChannels?.sync === "open"`,
		`window.__gridDTLSProofChannels?.awareness === "open"`,
		`transport.includes("browser sync: webrtc")`,
		`transport.includes("awareness: webrtc")`,
	} {
		if !strings.Contains(transport, condition) || !strings.Contains(defaultReady, condition) {
			t.Errorf("readiness condition missing: %s", condition)
		}
	}
	status := `document.querySelector("#status")?.classList.contains("status-ready")`
	if !strings.Contains(defaultReady, status) || strings.Contains(transport, status) {
		t.Fatal("only the default readiness expression should require ready status")
	}
}

func TestReplicaPairEvidenceRequiresExactIDs(t *testing.T) {
	for _, tc := range []struct {
		name   string
		peerID string
		sample browserProofSnapshot
		match  bool
	}{
		{name: "missing peer", peerID: "older", sample: browserProofSnapshot{LocalReplicaCID: "local replica: current", PeerReplicaCID: "peer observed replica: awaiting"}},
		{name: "missing local", peerID: "older", sample: browserProofSnapshot{PeerReplicaCID: "peer observed replica: older"}},
		{name: "wrong local", peerID: "older", sample: browserProofSnapshot{LocalReplicaCID: "local replica: older", PeerReplicaCID: "peer observed replica: older"}},
		{name: "matching pair is not stale", peerID: "older", sample: browserProofSnapshot{LocalReplicaCID: "local replica: current", PeerReplicaCID: "peer observed replica: current"}},
		{name: "stale pair even if green", peerID: "older", sample: browserProofSnapshot{LocalReplicaCID: "local replica: current", PeerReplicaCID: "peer observed replica: older", StatusClass: "status-ready"}, match: true},
		{name: "matching pair even if red", peerID: "current", sample: browserProofSnapshot{LocalReplicaCID: "local replica: current", PeerReplicaCID: "peer observed replica: current", StatusClass: "status-error"}, match: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := browserProofConfig{ExpectLocalReplicaID: "current", ExpectPeerReplicaID: tc.peerID}
			if got := tc.sample.matchesReplicaPair(config); got != tc.match {
				t.Fatalf("matchesReplicaPair = %t, want %t", got, tc.match)
			}
			gate := replicaPairExpression(config)
			if !strings.Contains(gate, `"local replica: current"`) ||
				!strings.Contains(gate, `"peer observed replica: `+tc.peerID+`"`) ||
				strings.Contains(gate, "status") {
				t.Fatalf("replica gate does not check only the expected pair: %s", gate)
			}
		})
	}
}

func TestBrowserProofPreferenceInjectionKeepsIdentityLiteral(t *testing.T) {
	config := browserProofConfig{
		ParticipantID: "framework-browser\"quoted",
		DisplayName:   "Framework <blue>",
		Color:         "#1d6fd6",
	}
	injection, err := config.preferenceInjection()
	if err != nil {
		t.Fatalf("preference injection: %v", err)
	}
	for _, marker := range []string{"grid-editor-participant-id", "framework-browser\\\"quoted", "Framework \\u003cblue\\u003e", "#1d6fd6"} {
		if !strings.Contains(injection, marker) {
			t.Fatalf("injection missing %q: %s", marker, injection)
		}
	}
}

func TestAddReplicaHashHashesReplicaAndRenderedText(t *testing.T) {
	replica := []byte("deterministic Automerge replica")
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/api/local/documents/demo/state" {
			t.Fatalf("state path = %q", request.URL.Path)
		}
		if err := json.NewEncoder(writer).Encode(relayState{ReplicaBase64: base64.StdEncoding.EncodeToString(replica)}); err != nil {
			t.Fatalf("encode state: %v", err)
		}
	}))
	defer server.Close()

	snapshot := browserProofSnapshot{EditorText: "visible document"}
	if err := addReplicaHash(server.URL, "demo", &snapshot); err != nil {
		t.Fatalf("add replica hash: %v", err)
	}
	if snapshot.ReplicaSHA256 == "" || snapshot.EditorTextSHA256 == "" {
		t.Fatalf("hashes were not recorded: %#v", snapshot)
	}
}

func TestWriteArtifactsWritesInspectablePNGAndJSON(t *testing.T) {
	directory := t.TempDir()
	snapshot := browserProofSnapshot{DocumentID: "demo", EditorText: "visible document"}
	if err := writeArtifacts(directory, &snapshot, []byte("png bytes")); err != nil {
		t.Fatalf("write artifacts: %v", err)
	}
	if snapshot.Screenshot != filepath.Join(directory, "browser.png") {
		t.Fatalf("screenshot = %q", snapshot.Screenshot)
	}
	for _, path := range []string{snapshot.Screenshot, filepath.Join(directory, "browser.json")} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
	}
}

func TestWriteReadyMarkerCreatesParentAndMarker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "ready")
	if err := writeReadyMarker(path); err != nil {
		t.Fatalf("write ready marker: %v", err)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read ready marker: %v", err)
	}
	if string(contents) != "ready\n" {
		t.Fatalf("ready marker = %q", contents)
	}
}

func TestAppendProofEventWritesTimestampedJSONLine(t *testing.T) {
	directory := t.TempDir()
	if err := appendProofEvent(directory, "transport-ready"); err != nil {
		t.Fatalf("append proof event: %v", err)
	}
	contents, err := os.ReadFile(filepath.Join(directory, "events.jsonl"))
	if err != nil {
		t.Fatalf("read proof event log: %v", err)
	}
	var event map[string]string
	if err := json.Unmarshal(contents, &event); err != nil {
		t.Fatalf("decode proof event: %v", err)
	}
	if event["event"] != "transport-ready" || event["at"] == "" {
		t.Fatalf("proof event = %#v", event)
	}
}
