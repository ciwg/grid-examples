package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadDocumentInputPreservesMarkdownSource(t *testing.T) {
	inputPath := filepath.Join(t.TempDir(), "meeting-minutes.md")
	want := []byte("# Meeting minutes\n\n- source stays unchanged\n")
	if err := os.WriteFile(inputPath, want, 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	got, format, err := readDocumentInput(inputPath, "")
	if err != nil {
		t.Fatalf("read markdown: %v", err)
	}
	if format != "markdown" {
		t.Fatalf("format = %q, want markdown", format)
	}
	if string(got) != string(want) {
		t.Fatalf("source = %q, want %q", got, want)
	}
	original, err := os.ReadFile(inputPath)
	if err != nil {
		t.Fatalf("read original fixture: %v", err)
	}
	if string(original) != string(want) {
		t.Fatalf("input file changed to %q, want %q", original, want)
	}
}

func TestReadDocumentInputRequiresExplicitFormatWithoutMarkdownExtension(t *testing.T) {
	inputPath := filepath.Join(t.TempDir(), "meeting-minutes")
	if err := os.WriteFile(inputPath, []byte("minutes"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	_, _, err := readDocumentInput(inputPath, "")
	if err == nil || !strings.Contains(err.Error(), "--format is required") {
		t.Fatalf("missing format error = %v", err)
	}
}

func TestDocumentExportEndpointAcceptsSnapshotIDAndSnapshotURL(t *testing.T) {
	endpoint, err := documentExportEndpoint("http://127.0.0.1:7025/", "snapshot-123", "markdown")
	if err != nil {
		t.Fatalf("snapshot id endpoint: %v", err)
	}
	if endpoint != "http://127.0.0.1:7025/api/snapshots/snapshot-123/export?format=markdown" {
		t.Fatalf("snapshot id endpoint = %q", endpoint)
	}
	endpoint, err = documentExportEndpoint("", "https://relay.example/api/snapshots/snapshot-123?existing=preserved", "html")
	if err != nil {
		t.Fatalf("snapshot URL endpoint: %v", err)
	}
	if endpoint != "https://relay.example/api/snapshots/snapshot-123/export?existing=preserved&format=html" {
		t.Fatalf("snapshot URL endpoint = %q", endpoint)
	}
}

func TestWriteDocumentFileAtomicallyWritesCompleteExport(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "minutes.md")
	want := []byte("# Reviewed minutes\n")
	if err := writeDocumentFileAtomically(outputPath, want); err != nil {
		t.Fatalf("write export: %v", err)
	}
	got, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read export: %v", err)
	}
	if string(got) != string(want) {
		t.Fatalf("export = %q, want %q", got, want)
	}
}

func TestDocumentCreateFromStdinWritesOnlyJSON(t *testing.T) {
	var received struct {
		Title   string `json:"title"`
		Format  string `json:"format"`
		Content string `json:"content"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/api/documents" {
			t.Errorf("request = %s %s", request.Method, request.URL.Path)
			http.NotFound(writer, request)
			return
		}
		if err := json.NewDecoder(request.Body).Decode(&received); err != nil {
			t.Errorf("decode create request: %v", err)
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		if _, err := writer.Write([]byte(`{"document_id":"document-from-stdin","editor_url":"http://editor.example/?doc=document-from-stdin","created":true}`)); err != nil {
			t.Errorf("write create response: %v", err)
		}
	}))
	defer server.Close()

	output := runDocumentCommandWithIO(t, "# Generated minutes\n", func() {
		documentCreate("create", []string{"--url", server.URL, "--title", "Generated minutes", "--format", "markdown", "--input", "-", "--json"})
	})
	if received.Title != "Generated minutes" || received.Format != "markdown" || received.Content != "# Generated minutes\n" {
		t.Fatalf("stdin create request = %#v", received)
	}
	var result map[string]any
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		t.Fatalf("stdout is not one JSON object: %q (%v)", output, err)
	}
	if result["document_id"] != "document-from-stdin" {
		t.Fatalf("create result = %#v", result)
	}
}

func TestDocumentExportToStdoutWritesOnlySnapshotBytes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/api/snapshots/snapshot-stdout/export" || request.URL.Query().Get("format") != "markdown" {
			t.Errorf("export request = %s", request.URL.String())
			http.NotFound(writer, request)
			return
		}
		if _, err := writer.Write([]byte("# Reviewed minutes\n")); err != nil {
			t.Errorf("write export response: %v", err)
		}
	}))
	defer server.Close()

	output := runDocumentCommandWithIO(t, "", func() {
		documentExport([]string{"--url", server.URL, "--snapshot", "snapshot-stdout", "--format", "markdown", "--output", "-"})
	})
	if output != "# Reviewed minutes\n" {
		t.Fatalf("stdout = %q, want exact snapshot bytes", output)
	}
}

func TestDocumentCreateDryRunValidatesWithoutMutation(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		called = true
		http.Error(writer, "dry run must not call the service", http.StatusInternalServerError)
	}))
	defer server.Close()
	output := runDocumentCommandWithIO(t, "# Valid minutes\n", func() {
		documentCreate("create", []string{"--url", server.URL, "--title", "Valid minutes", "--format", "markdown", "--input", "-", "--dry-run", "--json"})
	})
	if called {
		t.Fatal("dry run called the document service")
	}
	var result struct {
		Valid  bool   `json:"valid"`
		Bytes  int    `json:"bytes"`
		Format string `json:"format"`
	}
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		t.Fatalf("decode dry run output: %v", err)
	}
	if !result.Valid || result.Bytes != len("# Valid minutes\n") || result.Format != "markdown" {
		t.Fatalf("dry run result = %#v", result)
	}
}

func runDocumentCommandWithIO(t *testing.T, input string, command func()) string {
	t.Helper()
	inputReader, inputWriter, err := os.Pipe()
	if err != nil {
		t.Fatalf("create stdin pipe: %v", err)
	}
	outputReader, outputWriter, err := os.Pipe()
	if err != nil {
		closeDocumentTestFile(t, inputReader)
		closeDocumentTestFile(t, inputWriter)
		t.Fatalf("create stdout pipe: %v", err)
	}
	oldInput, oldOutput := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = inputReader, outputWriter
	t.Cleanup(func() {
		os.Stdin, os.Stdout = oldInput, oldOutput
		closeDocumentTestFile(t, inputReader)
		closeDocumentTestFile(t, inputWriter)
		closeDocumentTestFile(t, outputReader)
		closeDocumentTestFile(t, outputWriter)
	})
	if _, err := inputWriter.Write([]byte(input)); err != nil {
		t.Fatalf("write stdin: %v", err)
	}
	if err := inputWriter.Close(); err != nil {
		t.Fatalf("close stdin writer: %v", err)
	}
	command()
	if err := outputWriter.Close(); err != nil {
		t.Fatalf("close stdout writer: %v", err)
	}
	output, err := io.ReadAll(outputReader)
	if err != nil {
		t.Fatalf("read stdout: %v", err)
	}
	return string(output)
}

func closeDocumentTestFile(t *testing.T, file *os.File) {
	t.Helper()
	if err := file.Close(); err != nil && !strings.Contains(err.Error(), "file already closed") {
		t.Errorf("close test file: %v", err)
	}
}
