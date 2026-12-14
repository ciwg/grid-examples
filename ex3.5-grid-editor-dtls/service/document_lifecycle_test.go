package service_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/service"
)

func TestDocumentCreatePersistsEditableReplicaAndReviewSnapshot(t *testing.T) {
	root := t.TempDir()
	app := newLifecycleApp(t, root)
	minutes := []byte("# Working group minutes\n\n- first decision\n")
	document, created, err := app.CreateDocument(service.DocumentCreateRequest{
		Title: "Working group minutes", Format: "markdown", Content: minutes,
		Description: "Imported historical minutes", Tags: []string{"minutes"}, Collections: []string{"wg"}, IdempotencyKey: "import-1",
	})
	if err != nil || !created {
		t.Fatalf("create document created=%t err=%v", created, err)
	}
	if document.DocumentID == "" || document.ContentSHA256 == "" {
		t.Fatalf("incomplete document record: %#v", document)
	}
	state := app.State(document.DocumentID)
	if !state.SnapshotPresent || state.TextBase64 != base64.StdEncoding.EncodeToString(minutes) || state.ReplicaBase64 == "" {
		t.Fatalf("initial durable collaborative state = %#v", state)
	}

	retry, created, err := app.CreateDocument(service.DocumentCreateRequest{Title: "Working group minutes", Format: "markdown", Content: minutes, Description: "Imported historical minutes", Tags: []string{"minutes"}, Collections: []string{"wg"}, IdempotencyKey: "import-1"})
	if err != nil || created || retry.DocumentID != document.DocumentID {
		t.Fatalf("idempotent retry record=%#v created=%t err=%v", retry, created, err)
	}
	if _, _, err := app.CreateDocument(service.DocumentCreateRequest{Title: "Different", Format: "markdown", Content: []byte("# Different\n"), IdempotencyKey: "import-1"}); err == nil {
		t.Fatal("conflicting idempotency key unexpectedly succeeded")
	}

	snapshot, err := app.CreateReviewSnapshot(document.DocumentID, "Ready for review")
	if err != nil {
		t.Fatalf("create review snapshot: %v", err)
	}
	exported, err := app.ExportReviewSnapshot(snapshot.SnapshotID, "markdown")
	if err != nil || !bytes.Equal(exported, minutes) {
		t.Fatalf("snapshot markdown=%q err=%v", exported, err)
	}
	textExport, err := app.ExportReviewSnapshot(snapshot.SnapshotID, "text")
	if err != nil || !bytes.Equal(textExport, minutes) {
		t.Fatalf("snapshot text=%q err=%v", textExport, err)
	}
	htmlExport, err := app.ExportReviewSnapshot(snapshot.SnapshotID, "html")
	if err != nil {
		t.Fatalf("snapshot html: %v", err)
	}
	secondHTMLExport, err := app.ExportReviewSnapshot(snapshot.SnapshotID, "html")
	if err != nil || !bytes.Equal(htmlExport, secondHTMLExport) {
		t.Fatalf("snapshot html is not deterministic first=%q second=%q err=%v", htmlExport, secondHTMLExport, err)
	}
	updated := []byte("# Working group minutes\n\n- updated live minutes\n")
	if err := app.UpdateSyncSnapshot(document.DocumentID, base64.StdEncoding.EncodeToString(updated), state.ReplicaBase64); err != nil {
		t.Fatalf("update live snapshot: %v", err)
	}
	exported, err = app.ExportReviewSnapshot(snapshot.SnapshotID, "markdown")
	if err != nil || !bytes.Equal(exported, minutes) {
		t.Fatalf("immutable snapshot changed after live update: %q err=%v", exported, err)
	}

	restarted := newLifecycleApp(t, root)
	restartedState := restarted.State(document.DocumentID)
	if !restartedState.SnapshotPresent || restartedState.TextBase64 != base64.StdEncoding.EncodeToString(updated) {
		t.Fatalf("restart did not retain latest live snapshot: %#v", restartedState)
	}
	if _, found := restarted.Document(document.DocumentID); !found {
		t.Fatal("restart lost durable document discovery record")
	}
}

func TestConcurrentIdempotentDocumentCreateProducesOneDocument(t *testing.T) {
	app := newLifecycleApp(t, t.TempDir())
	request := service.DocumentCreateRequest{Title: "Concurrent minutes", Format: "markdown", Content: []byte("# Concurrent minutes\n"), IdempotencyKey: "concurrent-import"}
	type result struct {
		document service.DocumentRecord
		created  bool
		err      error
	}
	results := make(chan result, 2)
	var workers sync.WaitGroup
	for range 2 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			document, created, err := app.CreateDocument(request)
			results <- result{document: document, created: created, err: err}
		}()
	}
	workers.Wait()
	close(results)
	var documentID string
	createdCount := 0
	for result := range results {
		if result.err != nil {
			t.Fatalf("concurrent create: %v", result.err)
		}
		if documentID != "" && result.document.DocumentID != documentID {
			t.Fatalf("concurrent document ids differ: %q and %q", documentID, result.document.DocumentID)
		}
		documentID = result.document.DocumentID
		if result.created {
			createdCount++
		}
	}
	if createdCount != 1 {
		t.Fatalf("created count = %d, want 1", createdCount)
	}
	if documents := app.Documents("", "", "", true, 10); len(documents) != 1 || documents[0].DocumentID != documentID {
		t.Fatalf("durable documents = %#v, want only %q", documents, documentID)
	}
}

func TestDocumentHTTPCreateAndSnapshotExport(t *testing.T) {
	app := newLifecycleApp(t, t.TempDir())
	server := httptest.NewServer(service.NewServer(app).Handler())
	defer server.Close()
	requestBody := map[string]any{"title": "Imported minutes", "format": "markdown", "content": "# Imported\n", "description": "", "tags": []string{}, "collections": []string{}}
	encoded, err := json.Marshal(requestBody)
	if err != nil {
		t.Fatalf("encode create: %v", err)
	}
	request, err := http.NewRequest(http.MethodPost, server.URL+"/api/documents", bytes.NewReader(encoded))
	if err != nil {
		t.Fatalf("new create request: %v", err)
	}
	request.RemoteAddr = "127.0.0.1:7010"
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", "http-import")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("create request: %v", err)
	}
	defer closeLifecycleResponse(t, response.Body)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("create status=%d", response.StatusCode)
	}
	var created struct {
		DocumentID string `json:"document_id"`
		EditorURL  string `json:"editor_url"`
		Created    bool   `json:"created"`
	}
	if err := json.NewDecoder(response.Body).Decode(&created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	if created.DocumentID == "" || created.EditorURL == "" || !created.Created {
		t.Fatalf("create response=%#v", created)
	}

	snapshotRequest, err := http.NewRequest(http.MethodPost, server.URL+"/api/documents/"+created.DocumentID+"/snapshots", bytes.NewBufferString(`{"label":"Reviewed"}`))
	if err != nil {
		t.Fatalf("new snapshot request: %v", err)
	}
	snapshotRequest.RemoteAddr = "127.0.0.1:7011"
	snapshotRequest.Header.Set("Content-Type", "application/json")
	snapshotResponse, err := http.DefaultClient.Do(snapshotRequest)
	if err != nil {
		t.Fatalf("snapshot request: %v", err)
	}
	defer closeLifecycleResponse(t, snapshotResponse.Body)
	if snapshotResponse.StatusCode != http.StatusCreated {
		t.Fatalf("snapshot status=%d", snapshotResponse.StatusCode)
	}
	var snapshotResult struct {
		Snapshot service.ReviewSnapshot `json:"snapshot"`
	}
	if err := json.NewDecoder(snapshotResponse.Body).Decode(&snapshotResult); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	exportResponse, err := http.Get(server.URL + "/api/snapshots/" + snapshotResult.Snapshot.SnapshotID + "/export?format=markdown")
	if err != nil {
		t.Fatalf("export request: %v", err)
	}
	defer closeLifecycleResponse(t, exportResponse.Body)
	if exportResponse.StatusCode != http.StatusOK {
		t.Fatalf("export status=%d", exportResponse.StatusCode)
	}
	var exported bytes.Buffer
	if _, err := exported.ReadFrom(exportResponse.Body); err != nil {
		t.Fatalf("read export: %v", err)
	}
	if exported.String() != "# Imported\n" {
		t.Fatalf("exported=%q", exported.String())
	}
}

func TestDocumentCreateRejectsInvalidInputAndRemoteUnauthorizedMutation(t *testing.T) {
	app := newLifecycleApp(t, t.TempDir())
	for _, request := range []service.DocumentCreateRequest{
		{Title: "Empty", Format: "markdown", Content: nil},
		{Title: "Invalid UTF-8", Format: "markdown", Content: []byte{0xff}},
		{Title: "Wrong format", Format: "html", Content: []byte("<p>minutes</p>")},
		{Title: "Oversized", Format: "markdown", Content: bytes.Repeat([]byte("x"), (1<<19)+1)},
	} {
		if _, _, err := app.CreateDocument(request); err == nil {
			t.Fatalf("invalid create unexpectedly succeeded: %#v", request)
		}
	}
	request := httptest.NewRequest(http.MethodPost, "http://editor.example/api/documents", bytes.NewBufferString(`{"title":"Remote","format":"markdown","content":"# Minutes\n","description":"","tags":[],"collections":[]}`))
	request.RemoteAddr = "198.51.100.40:7000"
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	service.NewServer(app).Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("remote create status=%d, want %d", recorder.Code, http.StatusForbidden)
	}
	if documents := app.Documents("", "", "", true, 10); len(documents) != 0 {
		t.Fatalf("unauthorized remote create persisted documents: %#v", documents)
	}
	for _, body := range []string{
		`{"title":"Unknown field","format":"markdown","content":"# Minutes\n","description":"","tags":[],"collections":[],"unexpected":true}`,
		`{"title":`,
	} {
		malformedRequest := httptest.NewRequest(http.MethodPost, "http://editor.example/api/documents", bytes.NewBufferString(body))
		malformedRequest.RemoteAddr = "127.0.0.1:7000"
		malformedRequest.Header.Set("Content-Type", "application/json")
		malformedResponse := httptest.NewRecorder()
		service.NewServer(app).Handler().ServeHTTP(malformedResponse, malformedRequest)
		if malformedResponse.Code != http.StatusBadRequest {
			t.Fatalf("invalid JSON request status=%d body=%s", malformedResponse.Code, malformedResponse.Body.String())
		}
	}
}

func TestDocumentLifecycleRemoteCapabilityCreatesAndSnapshots(t *testing.T) {
	app, err := service.NewApp(t.TempDir(), service.AppOptions{
		RemoteAccessToken:   "datatracker-bootstrap",
		DocumentInitializer: service.NewNodeDocumentInitializer("node", filepath.Join("..", "cmd", "grid-nvim-sidecar", "src", "document-initializer.mjs")),
	})
	if err != nil {
		t.Fatalf("new lifecycle app: %v", err)
	}
	handler := service.NewServer(app).Handler()
	sessionRequest := httptest.NewRequest(http.MethodPost, "/api/document-lifecycle/session", bytes.NewBufferString(`{"participant_id":"datatracker-editor"}`))
	sessionRequest.RemoteAddr = "198.51.100.40:7000"
	sessionRequest.Header.Set("Content-Type", "application/json")
	sessionRequest.Header.Set("X-Grid-Access-Token", "datatracker-bootstrap")
	sessionResponse := httptest.NewRecorder()
	handler.ServeHTTP(sessionResponse, sessionRequest)
	if sessionResponse.Code != http.StatusOK {
		t.Fatalf("lifecycle session status=%d body=%s", sessionResponse.Code, sessionResponse.Body.String())
	}
	var session service.RemoteSession
	if err := json.Unmarshal(sessionResponse.Body.Bytes(), &session); err != nil {
		t.Fatalf("decode lifecycle session: %v", err)
	}
	if session.Capabilities["document_create"] == "" || session.Capabilities["snapshot"] == "" || session.Capabilities["document_read"] == "" {
		t.Fatalf("incomplete lifecycle capability session: %#v", session)
	}

	createRequest := httptest.NewRequest(http.MethodPost, "/api/documents", bytes.NewBufferString(`{"title":"Remote minutes","format":"markdown","content":"# Remote minutes\n","description":"","tags":[],"collections":[]}`))
	createRequest.RemoteAddr = "198.51.100.40:7000"
	createRequest.Header.Set("Content-Type", "application/json")
	createRequest.Header.Set("X-Grid-Participant-ID", "datatracker-editor")
	createRequest.Header.Set("Authorization", "Bearer "+session.Capabilities["document_create"])
	createResponse := httptest.NewRecorder()
	handler.ServeHTTP(createResponse, createRequest)
	if createResponse.Code != http.StatusCreated {
		t.Fatalf("remote create status=%d body=%s", createResponse.Code, createResponse.Body.String())
	}
	var created struct {
		DocumentID string `json:"document_id"`
	}
	if err := json.Unmarshal(createResponse.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode remote create: %v", err)
	}
	if created.DocumentID == "" {
		t.Fatalf("remote create omitted document id: %s", createResponse.Body.String())
	}
	unauthorizedRead := httptest.NewRequest(http.MethodGet, "/api/documents/"+created.DocumentID, nil)
	unauthorizedRead.RemoteAddr = "198.51.100.40:7000"
	unauthorizedReadResponse := httptest.NewRecorder()
	handler.ServeHTTP(unauthorizedReadResponse, unauthorizedRead)
	if unauthorizedReadResponse.Code != http.StatusForbidden || bytes.Contains(unauthorizedReadResponse.Body.Bytes(), []byte("Remote minutes")) {
		t.Fatalf("unauthorized read status=%d body=%q", unauthorizedReadResponse.Code, unauthorizedReadResponse.Body.String())
	}

	unauthorizedSnapshot := httptest.NewRequest(http.MethodPost, "/api/documents/"+created.DocumentID+"/snapshots", bytes.NewBufferString(`{"label":"Unauthorized"}`))
	unauthorizedSnapshot.RemoteAddr = "198.51.100.40:7000"
	unauthorizedSnapshot.Header.Set("Content-Type", "application/json")
	unauthorizedSnapshotResponse := httptest.NewRecorder()
	handler.ServeHTTP(unauthorizedSnapshotResponse, unauthorizedSnapshot)
	if unauthorizedSnapshotResponse.Code != http.StatusForbidden {
		t.Fatalf("unauthorized snapshot status=%d body=%s", unauthorizedSnapshotResponse.Code, unauthorizedSnapshotResponse.Body.String())
	}
	if snapshots := app.ReviewSnapshots(created.DocumentID); len(snapshots) != 0 {
		t.Fatalf("unauthorized snapshot persisted records: %#v", snapshots)
	}

	snapshotRequest := httptest.NewRequest(http.MethodPost, "/api/documents/"+created.DocumentID+"/snapshots", bytes.NewBufferString(`{"label":"Reviewed remote minutes"}`))
	snapshotRequest.RemoteAddr = "198.51.100.40:7000"
	snapshotRequest.Header.Set("Content-Type", "application/json")
	snapshotRequest.Header.Set("X-Grid-Participant-ID", "datatracker-editor")
	snapshotRequest.Header.Set("Authorization", "Bearer "+session.Capabilities["snapshot"])
	snapshotResponse := httptest.NewRecorder()
	handler.ServeHTTP(snapshotResponse, snapshotRequest)
	if snapshotResponse.Code != http.StatusCreated {
		t.Fatalf("remote snapshot status=%d body=%s", snapshotResponse.Code, snapshotResponse.Body.String())
	}
	var snapshotResult struct {
		Snapshot service.ReviewSnapshot `json:"snapshot"`
	}
	if err := json.Unmarshal(snapshotResponse.Body.Bytes(), &snapshotResult); err != nil {
		t.Fatalf("decode remote snapshot: %v", err)
	}
	if snapshotResult.Snapshot.SnapshotID == "" {
		t.Fatalf("remote snapshot omitted id: %s", snapshotResponse.Body.String())
	}
	unauthorizedExport := httptest.NewRequest(http.MethodGet, "/api/snapshots/"+snapshotResult.Snapshot.SnapshotID+"/export?format=markdown", nil)
	unauthorizedExport.RemoteAddr = "198.51.100.40:7000"
	unauthorizedExportResponse := httptest.NewRecorder()
	handler.ServeHTTP(unauthorizedExportResponse, unauthorizedExport)
	if unauthorizedExportResponse.Code != http.StatusForbidden || bytes.Contains(unauthorizedExportResponse.Body.Bytes(), []byte("# Remote minutes")) {
		t.Fatalf("unauthorized export status=%d body=%q", unauthorizedExportResponse.Code, unauthorizedExportResponse.Body.String())
	}
	listRequest := httptest.NewRequest(http.MethodGet, "/api/documents", nil)
	listRequest.RemoteAddr = "198.51.100.40:7000"
	listRequest.Header.Set("X-Grid-Participant-ID", "datatracker-editor")
	listRequest.Header.Set("Authorization", "Bearer "+session.Capabilities["document_read"])
	listResponse := httptest.NewRecorder()
	handler.ServeHTTP(listResponse, listRequest)
	if listResponse.Code != http.StatusOK || !bytes.Contains(listResponse.Body.Bytes(), []byte(created.DocumentID)) {
		t.Fatalf("remote document list status=%d body=%s", listResponse.Code, listResponse.Body.String())
	}
	exportRequest := httptest.NewRequest(http.MethodGet, "/api/snapshots/"+snapshotResult.Snapshot.SnapshotID+"/export?format=markdown", nil)
	exportRequest.RemoteAddr = "198.51.100.40:7000"
	exportRequest.Header.Set("X-Grid-Participant-ID", "datatracker-editor")
	exportRequest.Header.Set("Authorization", "Bearer "+session.Capabilities["document_read"])
	exportResponse := httptest.NewRecorder()
	handler.ServeHTTP(exportResponse, exportRequest)
	if exportResponse.Code != http.StatusOK || exportResponse.Body.String() != "# Remote minutes\n" {
		t.Fatalf("remote snapshot export status=%d body=%q", exportResponse.Code, exportResponse.Body.String())
	}
}

func newLifecycleApp(t *testing.T, root string) *service.App {
	t.Helper()
	app, err := service.NewApp(root, service.AppOptions{DocumentInitializer: service.NewNodeDocumentInitializer("node", filepath.Join("..", "cmd", "grid-nvim-sidecar", "src", "document-initializer.mjs"))})
	if err != nil {
		t.Fatalf("new lifecycle app: %v", err)
	}
	return app
}

func closeLifecycleResponse(t *testing.T, body io.Closer) {
	t.Helper()
	if err := body.Close(); err != nil {
		t.Errorf("close HTTP response: %v", err)
	}
}
