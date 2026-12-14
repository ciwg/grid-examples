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
