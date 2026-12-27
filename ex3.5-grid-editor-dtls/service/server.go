package service

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/web"
)

type Server struct {
	app              *App
	browserTransport string
	frameAncestors   string

	mu                   sync.Mutex
	syncSubscribers      map[string]map[chan struct{}]struct{}
	awarenessSubscribers map[string]map[chan struct{}]struct{}
}

func NewServer(app *App) *Server {
	return NewServerWithBrowserTransport(app, "webrtc")
}

// NewServerWithBrowserTransport configures the browser embodiment carriage
// without changing signed-envelope or direct-peer protocol behavior.
func NewServerWithBrowserTransport(app *App, browserTransport string) *Server {
	if browserTransport != "webrtc" && browserTransport != "websocket" && browserTransport != "polling" {
		browserTransport = "webrtc"
	}
	server := &Server{
		app:                  app,
		browserTransport:     browserTransport,
		syncSubscribers:      map[string]map[chan struct{}]struct{}{},
		awarenessSubscribers: map[string]map[chan struct{}]struct{}{},
	}
	app.SetLiveChangeHooks(server.notifySyncSubscribers, server.notifyAwarenessSubscribers)
	return server
}

// NewServerWithEmbedding enables host framing and requires document-scoped
// browser access throughout the instance. Source: DI-bonub; DI-mukuf.
func NewServerWithEmbedding(app *App, browserTransport string, embedParentOrigins []string) (*Server, error) {
	for _, origin := range embedParentOrigins {
		parsed, err := url.Parse(origin)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") ||
			parsed.Hostname() == "" || parsed.User != nil || parsed.Path != "" ||
			parsed.ForceQuery || parsed.RawQuery != "" || parsed.Fragment != "" ||
			strings.ContainsAny(origin, "*#;,\"' \t\r\n") {
			return nil, fmt.Errorf("embed parent must be an exact HTTP or HTTPS origin")
		}
	}
	server := NewServerWithBrowserTransport(app, browserTransport)
	if len(embedParentOrigins) != 0 {
		server.frameAncestors = "frame-ancestors " + strings.Join(embedParentOrigins, " ")
	}
	return server, nil
}

func (server *Server) allowsLocalBrowserAccess(request *http.Request) bool {
	// Intent: Hosted drafts require admission even when a local reverse
	// proxy forwards browser requests from loopback. Source: DI-mukuf.
	return server.frameAncestors == "" && requestIsLoopback(request)
}

func (server *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", server.handleIndex)
	mux.HandleFunc("/embed", server.handleIndex)
	mux.HandleFunc("/app.js", server.handleAppJS)
	mux.HandleFunc("/style.css", server.handleStyleCSS)
	mux.HandleFunc("/api/meta", server.handleMeta)
	mux.HandleFunc("/api/document-lifecycle/session", server.handleDocumentLifecycleSession)
	mux.HandleFunc("/api/browser-handoffs", server.handleBrowserHandoffs)
	mux.HandleFunc("/api/documents", server.handleDocuments)
	mux.HandleFunc("/api/documents/", server.handleDocumentAPI)
	mux.HandleFunc("/api/snapshots/", server.handleSnapshotAPI)
	mux.HandleFunc("/api/peer/messages", server.handlePeerMessages)
	mux.HandleFunc("/api/local/metadata/search", server.handleMetadataSearch)
	mux.HandleFunc("/api/published/", server.handlePublished)
	mux.HandleFunc("/api/local/documents/", server.handleLocalDocument)
	return mux
}

func (server *Server) handleIndex(writer http.ResponseWriter, request *http.Request) {
	embedded := request.URL.Path == "/embed"
	if (!embedded && request.URL.Path != "/") || (embedded && server.frameAncestors == "") {
		http.NotFound(writer, request)
		return
	}
	if embedded {
		writer.Header().Set("Content-Security-Policy", server.frameAncestors)
		writer.Header().Set("Referrer-Policy", "no-referrer")
	} else if server.frameAncestors != "" {
		writer.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
	}
	setStaticAssetHeaders(writer)
	writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	indexHTML := bytes.Replace(web.MustRead("index.html"), []byte("</head>"), []byte(`<script>window.__GRID_BROWSER_TRANSPORT__=`+fmt.Sprintf("%q;window.__GRID_EMBEDDED__=%t", server.browserTransport, embedded)+`;</script></head>`), 1)
	if _, err := writer.Write(indexHTML); err != nil {
		http.Error(writer, err.Error(), http.StatusInternalServerError)
	}
}

func (server *Server) handleAppJS(writer http.ResponseWriter, request *http.Request) {
	setStaticAssetHeaders(writer)
	writer.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	if _, err := writer.Write(web.MustRead("app.js")); err != nil {
		http.Error(writer, err.Error(), http.StatusInternalServerError)
	}
}

func (server *Server) handleStyleCSS(writer http.ResponseWriter, request *http.Request) {
	setStaticAssetHeaders(writer)
	writer.Header().Set("Content-Type", "text/css; charset=utf-8")
	if _, err := writer.Write(web.MustRead("style.css")); err != nil {
		http.Error(writer, err.Error(), http.StatusInternalServerError)
	}
}

func setStaticAssetHeaders(writer http.ResponseWriter) {
	// Intent: Force browsers to revalidate ex3's embedded UI assets after relay
	// upgrades so stale cached bundles do not keep calling the retired
	// bootstrap path and fail before the user can interact. Source: DI-povip
	writer.Header().Set("Cache-Control", "no-store, max-age=0")
	writer.Header().Set("Pragma", "no-cache")
	writer.Header().Set("Expires", "0")
}

func (server *Server) handleMeta(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, server.app.Meta())
}

func (server *Server) handleDocuments(writer http.ResponseWriter, request *http.Request) {
	switch request.Method {
	case http.MethodGet:
		if err := server.requireDocumentLifecycleRead(request); err != nil {
			http.Error(writer, err.Error(), http.StatusForbidden)
			return
		}
		limit := defaultFeedLimit
		if raw := request.URL.Query().Get("limit"); raw != "" {
			if _, err := fmt.Sscanf(raw, "%d", &limit); err != nil || limit < 1 || limit > maxFeedLimit {
				http.Error(writer, "invalid limit", http.StatusBadRequest)
				return
			}
		}
		writeJSON(writer, http.StatusOK, map[string]any{"documents": server.app.Documents(request.URL.Query().Get("query"), request.URL.Query().Get("tag"), request.URL.Query().Get("collection"), request.URL.Query().Get("include_archived") == "true", limit)})
	case http.MethodPost:
		if err := server.requireDocumentLifecycleMutation(request, ""); err != nil {
			http.Error(writer, err.Error(), http.StatusForbidden)
			return
		}
		request.Body = http.MaxBytesReader(writer, request.Body, maxDocumentImportBytes*2)
		var payload struct {
			Title       string   `json:"title"`
			Format      string   `json:"format"`
			Content     string   `json:"content"`
			Description string   `json:"description"`
			Tags        []string `json:"tags"`
			Collections []string `json:"collections"`
		}
		if err := decodeJSONBody(writer, request, &payload); err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}
		record, created, err := server.app.CreateDocument(DocumentCreateRequest{Title: payload.Title, Format: payload.Format, Content: []byte(payload.Content), Description: payload.Description, Tags: payload.Tags, Collections: payload.Collections, IdempotencyKey: request.Header.Get("Idempotency-Key")})
		if err != nil {
			status := http.StatusBadRequest
			if strings.Contains(err.Error(), "idempotency key conflicts") {
				status = http.StatusConflict
			}
			http.Error(writer, err.Error(), status)
			return
		}
		status := http.StatusOK
		if created {
			status = http.StatusCreated
		}
		writeJSON(writer, status, map[string]any{"document_id": record.DocumentID, "title": record.Title, "format": record.Format, "bytes": record.Bytes, "content_sha256": record.ContentSHA256, "editor_url": requestBaseURL(request) + "/?doc=" + url.QueryEscape(record.DocumentID), "created": created})
	default:
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (server *Server) handleDocumentLifecycleSession(writer http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodPost {
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	request.Body = http.MaxBytesReader(writer, request.Body, 8*1024)
	var payload struct {
		ParticipantID string `json:"participant_id"`
	}
	if err := decodeJSONBody(writer, request, &payload); err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	if err := server.requireSessionBootstrap(request); err != nil {
		http.Error(writer, err.Error(), http.StatusForbidden)
		return
	}
	session, err := server.app.IssueDocumentLifecycleSession(payload.ParticipantID)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(writer, http.StatusOK, session)
}

func (server *Server) handleBrowserHandoffs(writer http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodPost {
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := server.requireBrowserHandoffBootstrap(request); err != nil {
		http.Error(writer, "bootstrap authorization denied", http.StatusForbidden)
		return
	}
	request.Body = http.MaxBytesReader(writer, request.Body, 8*1024)
	var payload struct {
		DocumentID       string `json:"document_id"`
		ParticipantID    string `json:"participant_id"`
		ExpiresInSeconds int    `json:"expires_in_seconds"`
		View             string `json:"view"`
		DisplayName      string `json:"display_name"`
	}
	if err := decodeJSONBody(writer, request, &payload); err != nil {
		http.Error(writer, "invalid browser handoff request", http.StatusBadRequest)
		return
	}
	if payload.View == browserHandoffViewEmbed && server.frameAncestors == "" {
		http.Error(writer, "embedded editor is disabled", http.StatusBadRequest)
		return
	}
	handoff, err := server.app.CreateBrowserHandoff(BrowserHandoffRequest{
		DocumentID:       payload.DocumentID,
		ParticipantID:    payload.ParticipantID,
		ExpiresInSeconds: payload.ExpiresInSeconds,
		View:             payload.View,
		// Intent: Pass the authorized host's label to the handoff without
		// including it in the launch URL. Source: DI-lifir.
		DisplayName: payload.DisplayName,
	})
	if err != nil {
		status := http.StatusBadRequest
		if err.Error() == "document not found" {
			status = http.StatusNotFound
		}
		http.Error(writer, err.Error(), status)
		return
	}
	// Intent: Return only an opaque, one-time browser exchange URL. The
	// long-lived bootstrap credential authenticates this server-to-server call
	// but is never represented in a browser-facing value. Source: DI-sokor.
	query := url.Values{}
	query.Set("doc", handoff.DocumentID)
	query.Set("handoff", handoff.Token)
	query.Set("participant_id", handoff.ParticipantID)
	path := "/"
	if handoff.View == browserHandoffViewEmbed {
		path = "/embed"
	}
	writeJSON(writer, http.StatusCreated, map[string]any{
		"document_id": handoff.DocumentID, "participant_id": handoff.ParticipantID,
		"expires_at":  handoff.ExpiresAt,
		"handoff_url": requestBaseURL(request) + path + "?" + query.Encode(),
	})
}

func (server *Server) handleDocumentAPI(writer http.ResponseWriter, request *http.Request) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(request.URL.Path, "/api/documents/"), "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(writer, request)
		return
	}
	documentID := parts[0]
	if len(parts) == 1 {
		if request.Method != http.MethodGet {
			http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := server.requireDocumentLifecycleRead(request); err != nil {
			http.Error(writer, err.Error(), http.StatusForbidden)
			return
		}
		record, found := server.app.Document(documentID)
		if !found {
			http.NotFound(writer, request)
			return
		}
		writeJSON(writer, http.StatusOK, map[string]any{"document": record, "editor_url": requestBaseURL(request) + "/?doc=" + url.QueryEscape(documentID)})
		return
	}
	if len(parts) != 2 || parts[1] != "snapshots" {
		http.NotFound(writer, request)
		return
	}
	switch request.Method {
	case http.MethodGet:
		if err := server.requireDocumentLifecycleRead(request); err != nil {
			http.Error(writer, err.Error(), http.StatusForbidden)
			return
		}
		if _, found := server.app.Document(documentID); !found {
			http.NotFound(writer, request)
			return
		}
		writeJSON(writer, http.StatusOK, map[string]any{"snapshots": server.app.ReviewSnapshots(documentID)})
	case http.MethodPost:
		if err := server.requireDocumentLifecycleMutation(request, documentID); err != nil {
			http.Error(writer, err.Error(), http.StatusForbidden)
			return
		}
		var payload struct {
			Label string `json:"label"`
		}
		if err := decodeJSONBody(writer, request, &payload); err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}
		snapshot, err := server.app.CreateReviewSnapshot(documentID, payload.Label)
		if err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(writer, http.StatusCreated, map[string]any{"snapshot": snapshot, "snapshot_url": requestBaseURL(request) + "/api/snapshots/" + url.PathEscape(snapshot.SnapshotID)})
	default:
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (server *Server) handleSnapshotAPI(writer http.ResponseWriter, request *http.Request) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(request.URL.Path, "/api/snapshots/"), "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(writer, request)
		return
	}
	if err := server.requireDocumentLifecycleRead(request); err != nil {
		http.Error(writer, err.Error(), http.StatusForbidden)
		return
	}
	snapshot, found := server.app.ReviewSnapshot(parts[0])
	if !found {
		http.NotFound(writer, request)
		return
	}
	if len(parts) == 1 {
		if request.Method != http.MethodGet {
			http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(writer, http.StatusOK, snapshot)
		return
	}
	if len(parts) != 2 || parts[1] != "export" || request.Method != http.MethodGet {
		http.NotFound(writer, request)
		return
	}
	format := request.URL.Query().Get("format")
	contents, err := server.app.ExportReviewSnapshot(snapshot.SnapshotID, format)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	if format == "html" {
		writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	} else {
		writer.Header().Set("Content-Type", "text/plain; charset=utf-8")
	}
	if _, err := writer.Write(contents); err != nil {
		http.Error(writer, err.Error(), http.StatusInternalServerError)
	}
}

// requireDocumentLifecycleMutation preserves the existing loopback automation
// boundary while allowing DataTracker-authorized actors to use short-lived,
// participant-bound lifecycle capabilities. Source: DI-gofup.
func (server *Server) requireDocumentLifecycleMutation(request *http.Request, documentID string) error {
	if server.allowsLocalBrowserAccess(request) {
		return nil
	}
	participantID := request.Header.Get("X-Grid-Participant-ID")
	if err := validateParticipantID(participantID); err != nil {
		return server.recordDocumentLifecycleAdmissionError(err)
	}
	token := bearerToken(request)
	if token == "" {
		return server.recordDocumentLifecycleAdmissionError(fmt.Errorf("remote document lifecycle mutation requires a bearer capability"))
	}
	expectedDocumentID, expectedAction := documentLifecycleCapabilityID, "create"
	if documentID != "" {
		expectedDocumentID, expectedAction = "*", "snapshot"
	}
	if _, err := server.verifyMutationCapability(token, participantID, expectedDocumentID, server.app.metadataPCID.String(), expectedAction); err != nil {
		return server.recordDocumentLifecycleAdmissionError(err)
	}
	return nil
}

func (server *Server) recordDocumentLifecycleAdmissionError(cause error) error {
	err := fmt.Errorf("remote document lifecycle mutation denied: %w", cause)
	if diagnosticErr := server.app.RecordAdmissionDiagnostic("http", err.Error()); diagnosticErr != nil {
		return fmt.Errorf("%w (record admission diagnostic: %v)", err, diagnosticErr)
	}
	return err
}

// requireDocumentLifecycleRead applies the same participant-bound capability
// boundary to generic discovery and immutable export as to lifecycle writes.
// Source: DI-gofup.
func (server *Server) requireDocumentLifecycleRead(request *http.Request) error {
	if server.allowsLocalBrowserAccess(request) {
		return nil
	}
	participantID := request.Header.Get("X-Grid-Participant-ID")
	if err := validateParticipantID(participantID); err != nil {
		return server.recordDocumentLifecycleAdmissionError(err)
	}
	token := bearerToken(request)
	if token == "" {
		return server.recordDocumentLifecycleAdmissionError(fmt.Errorf("remote document lifecycle read requires a bearer capability"))
	}
	if _, err := server.verifyMutationCapability(token, participantID, "*", server.app.metadataPCID.String(), "read"); err != nil {
		return server.recordDocumentLifecycleAdmissionError(err)
	}
	return nil
}

func (server *Server) handlePeerMessages(writer http.ResponseWriter, request *http.Request) {
	// Intent: Public relay-wide feeds and catalogs lack document scope.
	// Hosted drafts are carried through authenticated document routes. Source: DI-mukuf.
	if server.frameAncestors != "" {
		http.NotFound(writer, request)
		return
	}
	switch request.Method {
	case http.MethodGet:
		since := uint64(0)
		limit := defaultFeedLimit
		if raw := request.URL.Query().Get("since"); raw != "" {
			if _, err := fmt.Sscanf(raw, "%d", &since); err != nil {
				http.Error(writer, "invalid since", http.StatusBadRequest)
				return
			}
		}
		if raw := request.URL.Query().Get("limit"); raw != "" {
			if _, err := fmt.Sscanf(raw, "%d", &limit); err != nil {
				http.Error(writer, "invalid limit", http.StatusBadRequest)
				return
			}
		}
		messages, nextOffset := server.app.PeerMessagesSince(since, limit)
		writeJSON(writer, http.StatusOK, peerResponse{Messages: messages, NextOffset: nextOffset})
	case http.MethodPost:
		request.Body = http.MaxBytesReader(writer, request.Body, maxChangeBytesLen*8)
		var payload struct {
			Messages []string `json:"messages"`
		}
		if err := decodeJSONBody(writer, request, &payload); err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}
		for _, raw := range payload.Messages {
			if err := server.app.IngestRawBase64(raw); err != nil {
				http.Error(writer, err.Error(), http.StatusBadRequest)
				return
			}
		}
		writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
	default:
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (server *Server) handleLocalDocument(writer http.ResponseWriter, request *http.Request) {
	path := strings.TrimPrefix(request.URL.Path, "/api/local/documents/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) != 2 {
		http.NotFound(writer, request)
		return
	}
	documentID := parts[0]
	if err := validateDocumentID(documentID); err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	action := parts[1]
	if server.frameAncestors != "" && request.Method == http.MethodGet {
		// Intent: The frame and standalone URLs share the same editor data.
		// Authenticate draft-bearing reads even outside the frame. Source: DI-mukuf.
		var protocolCID string
		switch action {
		case "state", "sync", "trace", "metadata", "published":
			protocolCID = server.app.documentPCID.String()
		case "awareness":
			protocolCID = server.app.awarenessPCID.String()
		}
		if protocolCID != "" {
			if _, err := server.verifyMutationCapability(bearerToken(request), "", documentID, protocolCID, "mutate"); err != nil {
				http.Error(writer, "browser draft access denied", http.StatusForbidden)
				return
			}
		}
	}
	switch action {
	case "state":
		if request.Method != http.MethodGet {
			http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(writer, http.StatusOK, server.app.State(documentID))
	case "trace":
		if request.Method != http.MethodGet {
			http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		limit := defaultFeedLimit
		if raw := request.URL.Query().Get("limit"); raw != "" {
			if _, err := fmt.Sscanf(raw, "%d", &limit); err != nil {
				http.Error(writer, "invalid limit", http.StatusBadRequest)
				return
			}
		}
		writeJSON(writer, http.StatusOK, server.app.Trace(documentID, limit))
	case "sync":
		server.handleSync(writer, request, documentID)
	case "snapshot":
		server.handleSnapshot(writer, request, documentID)
	case "session":
		server.handleSession(writer, request, documentID)
	case "browser-handoff":
		server.handleBrowserHandoff(writer, request, documentID)
	case "sync-socket":
		server.handleSyncSocket(writer, request, documentID)
	case "webrtc-offer":
		server.handleWebRTCOffer(writer, request, documentID)
	case "awareness":
		server.handleAwareness(writer, request, documentID)
	case "awareness-socket":
		server.handleAwarenessSocket(writer, request, documentID)
	case "published":
		server.handlePublishedList(writer, request, documentID)
	case "publish":
		server.handlePublish(writer, request, documentID)
	case "restore-published-version":
		server.handleRestorePublishedVersion(writer, request, documentID)
	case "metadata":
		server.handleMetadata(writer, request, documentID)
	default:
		http.NotFound(writer, request)
	}
}

func (server *Server) handleMetadataSearch(writer http.ResponseWriter, request *http.Request) {
	// Intent: Public relay-wide feeds and catalogs lack document scope.
	// Hosted drafts are carried through authenticated document routes. Source: DI-mukuf.
	if server.frameAncestors != "" {
		http.NotFound(writer, request)
		return
	}
	if request.Method != http.MethodGet {
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	query := request.URL.Query().Get("q")
	includeArchived := request.URL.Query().Get("include_archived") == "true"
	writeJSON(writer, http.StatusOK, map[string]any{
		"query":            query,
		"include_archived": includeArchived,
		"results":          server.app.SearchMetadata(query, includeArchived),
	})
}

func (server *Server) handlePublished(writer http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodGet {
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// Intent: Keep publish/import exchange fetchable by explicit manifest URL so
	// importers resolve a durable handoff artifact instead of silently joining
	// the live relay feed. Source: DI-tavul; DI-gosaf
	writer.Header().Set("Access-Control-Allow-Origin", "*")
	envelopeCID := strings.TrimPrefix(request.URL.Path, "/api/published/")
	if envelopeCID == "" {
		http.NotFound(writer, request)
		return
	}
	resolved, err := server.app.ResolvePublished(envelopeCID)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusNotFound)
		return
	}
	writeJSON(writer, http.StatusOK, resolved)
}

func (server *Server) handleSync(writer http.ResponseWriter, request *http.Request, documentID string) {
	switch request.Method {
	case http.MethodGet:
		since := uint64(0)
		limit := defaultFeedLimit
		if raw := request.URL.Query().Get("since"); raw != "" {
			if _, err := fmt.Sscanf(raw, "%d", &since); err != nil {
				http.Error(writer, "invalid since", http.StatusBadRequest)
				return
			}
		}
		if raw := request.URL.Query().Get("limit"); raw != "" {
			if _, err := fmt.Sscanf(raw, "%d", &limit); err != nil {
				http.Error(writer, "invalid limit", http.StatusBadRequest)
				return
			}
		}
		writeJSON(writer, http.StatusOK, server.app.SyncFeed(documentID, since, limit))
	case http.MethodPost:
		request.Body = http.MaxBytesReader(writer, request.Body, maxChangeBytesLen*4)
		var payload struct {
			ParticipantID string `json:"participant_id"`
			RecipientID   string `json:"recipient_id"`
			MessageBase64 string `json:"message_base64"`
			TextBase64    string `json:"text_base64"`
			ReplicaBase64 string `json:"replica_base64"`
			Embodiment    string `json:"embodiment"`
		}
		if err := decodeJSONBody(writer, request, &payload); err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}
		if err := server.requireMutationAccess(request, payload.ParticipantID, documentID, server.app.documentPCID.String()); err != nil {
			http.Error(writer, err.Error(), http.StatusForbidden)
			return
		}
		// Intent: Keep the relay HTTP surface explicit about CRDT sync so browser
		// and sidecar clients exchange signed Automerge messages through a stable
		// endpoint instead of overloading snapshot-oriented routes. Source:
		// DI-ramuv; DI-lumek
		record, err := server.app.PostSync(documentID, payload.ParticipantID, payload.RecipientID, payload.MessageBase64, payload.Embodiment, payload.TextBase64, payload.ReplicaBase64)
		if err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(writer, http.StatusOK, record)
	default:
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (server *Server) handleSnapshot(writer http.ResponseWriter, request *http.Request, documentID string) {
	if request.Method != http.MethodPost {
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	request.Body = http.MaxBytesReader(writer, request.Body, maxChangeBytesLen*4)
	var payload struct {
		ParticipantID string          `json:"participant_id"`
		TextBase64    string          `json:"text_base64"`
		ReplicaBase64 string          `json:"replica_base64"`
		AppliedCursor json.RawMessage `json:"applied_cursor"`
	}
	if err := decodeJSONBody(writer, request, &payload); err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	if err := server.requireMutationAccess(request, payload.ParticipantID, documentID, server.app.documentPCID.String()); err != nil {
		http.Error(writer, err.Error(), http.StatusForbidden)
		return
	}
	// Intent: Preserve the existing cursorless endpoint for legacy callers while
	// treating an explicit zero as a checked replay boundary. Source: DI-tonad.
	var err error
	if payload.AppliedCursor == nil {
		err = server.app.UpdateSyncSnapshot(documentID, payload.TextBase64, payload.ReplicaBase64)
	} else {
		var appliedCursor *uint64
		if decodeErr := json.Unmarshal(payload.AppliedCursor, &appliedCursor); decodeErr != nil || appliedCursor == nil {
			http.Error(writer, "applied_cursor must be an unsigned JSON integer", http.StatusBadRequest)
			return
		}
		err = server.app.UpdateSyncSnapshotAtCursor(documentID, payload.TextBase64, payload.ReplicaBase64, *appliedCursor)
	}
	if errors.Is(err, errSnapshotCursorConflict) {
		http.Error(writer, err.Error(), http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(writer, http.StatusOK, server.app.State(documentID))
}

func (server *Server) handleAwareness(writer http.ResponseWriter, request *http.Request, documentID string) {
	switch request.Method {
	case http.MethodGet:
		writeJSON(writer, http.StatusOK, map[string]any{
			"document_id": documentID,
			"awareness":   server.app.AwarenessState(documentID),
		})
	case http.MethodPost:
		request.Body = http.MaxBytesReader(writer, request.Body, 16*1024)
		var payload struct {
			ParticipantID string `json:"participant_id"`
			Cursor        int    `json:"cursor"`
			Head          int    `json:"head"`
			Typing        bool   `json:"typing"`
			DisplayName   string `json:"display_name"`
			Color         string `json:"color"`
			Embodiment    string `json:"embodiment"`
			ReplicaCID    string `json:"replica_cid"`
		}
		if err := decodeJSONBody(writer, request, &payload); err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}
		if err := server.requireMutationAccess(request, payload.ParticipantID, documentID, server.app.awarenessPCID.String()); err != nil {
			http.Error(writer, err.Error(), http.StatusForbidden)
			return
		}
		if err := server.app.UpdateAwareness(documentID, payload.ParticipantID, payload.Cursor, payload.Head, payload.Typing, payload.DisplayName, payload.Color, payload.Embodiment, payload.ReplicaCID); err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
	default:
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (server *Server) handlePublishedList(writer http.ResponseWriter, request *http.Request, documentID string) {
	if request.Method != http.MethodGet {
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{
		"document_id": documentID,
		"published":   server.app.Published(documentID),
	})
}

func (server *Server) handleRestorePublishedVersion(writer http.ResponseWriter, request *http.Request, documentID string) {
	if request.Method != http.MethodPost {
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	request.Body = http.MaxBytesReader(writer, request.Body, maxChangeBytesLen*4)
	var payload struct {
		ParticipantID     string `json:"participant_id"`
		SourceManifestCID string `json:"source_manifest_cid"`
		LiveChangeBase64  string `json:"live_change_base64"`
		Embodiment        string `json:"embodiment"`
	}
	if err := decodeJSONBody(writer, request, &payload); err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	if err := server.requireMutationAccess(request, payload.ParticipantID, documentID, server.app.restorePCID.String()); err != nil {
		http.Error(writer, err.Error(), http.StatusForbidden)
		return
	}
	// Intent: Admit only a pCID-scoped, atomic restore promise so a selected
	// publication and its exact continuing CRDT change cannot be split into
	// unrelated mutable operations. Source: DI-tibum; DI-lihud.
	record, err := server.app.RestorePublishedVersion(documentID, payload.ParticipantID, payload.SourceManifestCID, payload.LiveChangeBase64, payload.Embodiment)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"record": record})
}

func (server *Server) handleSession(writer http.ResponseWriter, request *http.Request, documentID string) {
	if request.Method != http.MethodPost {
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	request.Body = http.MaxBytesReader(writer, request.Body, 8*1024)
	var payload struct {
		ParticipantID string `json:"participant_id"`
	}
	if err := decodeJSONBody(writer, request, &payload); err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	if err := server.requireSessionBootstrap(request); err != nil {
		http.Error(writer, err.Error(), http.StatusForbidden)
		return
	}
	session, err := server.app.IssueRemoteSession(documentID, payload.ParticipantID)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(writer, http.StatusOK, session)
}

func (server *Server) handleBrowserHandoff(writer http.ResponseWriter, request *http.Request, documentID string) {
	if request.Method != http.MethodPost {
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	request.Body = http.MaxBytesReader(writer, request.Body, 8*1024)
	var payload struct {
		Handoff       string `json:"handoff"`
		ParticipantID string `json:"participant_id"`
	}
	if err := decodeJSONBody(writer, request, &payload); err != nil {
		http.Error(writer, "browser handoff denied", http.StatusForbidden)
		return
	}
	session, err := server.app.ConsumeBrowserHandoff(documentID, payload.ParticipantID, payload.Handoff)
	if err != nil {
		// Intent: Preserve the opaque handoff's secrecy in diagnostics and make
		// every failed consumption indistinguishable to browser callers. Source:
		// DI-sokor.
		if diagnosticErr := server.app.RecordAdmissionDiagnostic("browser-handoff", "browser handoff denied"); diagnosticErr != nil {
			http.Error(writer, "browser handoff denied", http.StatusForbidden)
			return
		}
		http.Error(writer, "browser handoff denied", http.StatusForbidden)
		return
	}
	writeJSON(writer, http.StatusOK, session)
}

func (server *Server) handleMetadata(writer http.ResponseWriter, request *http.Request, documentID string) {
	switch request.Method {
	case http.MethodGet:
		writeJSON(writer, http.StatusOK, server.app.Metadata(documentID))
	case http.MethodPost:
		request.Body = http.MaxBytesReader(writer, request.Body, 128*1024)
		var payload struct {
			ParticipantID string   `json:"participant_id"`
			Title         string   `json:"title"`
			Description   string   `json:"description"`
			Summary       string   `json:"summary"`
			Tags          []string `json:"tags"`
			Collections   []string `json:"collections"`
			Favorite      bool     `json:"favorite"`
			Archived      bool     `json:"archived"`
			Embodiment    string   `json:"embodiment"`
		}
		if err := decodeJSONBody(writer, request, &payload); err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}
		if err := server.requireMutationAccess(request, payload.ParticipantID, documentID, server.app.metadataPCID.String()); err != nil {
			http.Error(writer, err.Error(), http.StatusForbidden)
			return
		}
		record, err := server.app.UpdateMetadata(
			documentID,
			payload.ParticipantID,
			payload.Title,
			payload.Description,
			payload.Summary,
			payload.Tags,
			payload.Collections,
			payload.Favorite,
			payload.Archived,
			payload.Embodiment,
		)
		if err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(writer, http.StatusOK, record)
	default:
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (server *Server) handlePublish(writer http.ResponseWriter, request *http.Request, documentID string) {
	if request.Method != http.MethodPost {
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	request.Body = http.MaxBytesReader(writer, request.Body, maxPublishBytesLen*12)
	var payload struct {
		ParticipantID     string `json:"participant_id"`
		SourceKind        string `json:"source_kind"`
		SourceVersionID   string `json:"source_version_id"`
		SourceVersionName string `json:"source_version_name"`
		Title             string `json:"title"`
		Summary           string `json:"summary"`
		TextBase64        string `json:"text_base64"`
		ReplicaBase64     string `json:"replica_base64"`
		Embodiment        string `json:"embodiment"`
	}
	if err := decodeJSONBody(writer, request, &payload); err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	if err := server.requireMutationAccess(request, payload.ParticipantID, documentID, server.app.publishPCID.String()); err != nil {
		http.Error(writer, err.Error(), http.StatusForbidden)
		return
	}
	textBytes, err := base64.StdEncoding.DecodeString(payload.TextBase64)
	if err != nil {
		http.Error(writer, "invalid text base64", http.StatusBadRequest)
		return
	}
	replicaBytes, err := base64.StdEncoding.DecodeString(payload.ReplicaBase64)
	if err != nil {
		http.Error(writer, "invalid replica base64", http.StatusBadRequest)
		return
	}
	// Intent: Publish through a separate relay endpoint so clients can request
	// durable exchange manifests without overloading live CRDT sync, while
	// reusing the same remote-capability gate as the other document mutation
	// surfaces. Source: DI-tavul; DI-gosaf; DI-povip
	record, err := server.app.PublishDocument(
		documentID,
		payload.ParticipantID,
		payload.SourceKind,
		payload.SourceVersionID,
		payload.SourceVersionName,
		payload.Title,
		payload.Summary,
		textBytes,
		replicaBytes,
		payload.Embodiment,
	)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{
		"record":       record,
		"manifest_url": fmt.Sprintf("%s/api/published/%s", requestBaseURL(request), record.EnvelopeCID),
	})
}

func requestBaseURL(request *http.Request) string {
	scheme := "http"
	if forwarded := strings.TrimSpace(request.Header.Get("X-Forwarded-Proto")); forwarded != "" {
		if comma := strings.Index(forwarded, ","); comma >= 0 {
			forwarded = forwarded[:comma]
		}
		forwarded = strings.TrimSpace(forwarded)
		if forwarded != "" {
			scheme = forwarded
		}
	} else if request.TLS != nil {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s", scheme, request.Host)
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	if err := json.NewEncoder(writer).Encode(value); err != nil {
		http.Error(writer, err.Error(), http.StatusInternalServerError)
	}
}

func (server *Server) requireMutationAccess(request *http.Request, participantID string, documentID string, protocolCID string) error {
	// Intent: Preserve loopback's zero-config local workflow while requiring a
	// short-lived relay-signed capability for non-loopback mutation, so ex3 can
	// run across machines without exposing an unauthenticated signer. Source:
	// DI-povip
	if server.allowsLocalBrowserAccess(request) {
		return nil
	}
	if participantID == "" {
		err := fmt.Errorf("participant_id is required for remote mutation")
		if diagnosticErr := server.app.RecordAdmissionDiagnostic("http", err.Error()); diagnosticErr != nil {
			return fmt.Errorf("%w (record admission diagnostic: %v)", err, diagnosticErr)
		}
		return err
	}
	token := bearerToken(request)
	if token == "" {
		err := fmt.Errorf("remote mutation requires a bearer capability")
		if diagnosticErr := server.app.RecordAdmissionDiagnostic("http", err.Error()); diagnosticErr != nil {
			return fmt.Errorf("%w (record admission diagnostic: %v)", err, diagnosticErr)
		}
		return err
	}
	if _, err := server.verifyMutationCapability(token, participantID, documentID, protocolCID, "mutate"); err != nil {
		if diagnosticErr := server.app.RecordAdmissionDiagnostic("http", err.Error()); diagnosticErr != nil {
			return fmt.Errorf("%w (record admission diagnostic: %v)", err, diagnosticErr)
		}
		return err
	}
	return nil
}

// verifyMutationCapability accepts only capabilities minted by this relay.
// Verifying a signature alone is insufficient because an unrelated key holder
// could otherwise mint a self-consistent but unauthorized capability. Source:
// DI-povip.
func (server *Server) verifyMutationCapability(token, participantID, documentID, protocolCID, action string) (mutationCapabilityClaims, error) {
	claims, err := verifyMutationCapability(token, participantID, documentID, protocolCID, action, time.Now().UTC())
	if err != nil {
		return mutationCapabilityClaims{}, err
	}
	if claims.Issuer != server.app.identity.KeyID() {
		return mutationCapabilityClaims{}, fmt.Errorf("capability issuer is not this relay")
	}
	return claims, nil
}

func (server *Server) requireSessionBootstrap(request *http.Request) error {
	// Intent: Keep the long-lived admission secret out of ex3's steady-state
	// mutation traffic by using it only for remote session bootstrap, while
	// allowing loopback clients to keep the old zero-config local path. Source:
	// DI-povip
	if server.allowsLocalBrowserAccess(request) {
		return nil
	}
	if !server.app.RemoteAccessEnabled() {
		err := fmt.Errorf("remote mutation bootstrap is disabled")
		if diagnosticErr := server.app.RecordAdmissionDiagnostic("http", err.Error()); diagnosticErr != nil {
			return fmt.Errorf("%w (record admission diagnostic: %v)", err, diagnosticErr)
		}
		return err
	}
	if server.app.ValidateRemoteAccessToken(request.Header.Get("X-Grid-Access-Token")) {
		return nil
	}
	if server.frameAncestors == "" && server.app.ValidateRemoteAccessToken(request.URL.Query().Get("access_token")) {
		return nil
	}
	err := fmt.Errorf("remote session bootstrap requires X-Grid-Access-Token")
	if diagnosticErr := server.app.RecordAdmissionDiagnostic("http", err.Error()); diagnosticErr != nil {
		return fmt.Errorf("%w (record admission diagnostic: %v)", err, diagnosticErr)
	}
	return err
}

func (server *Server) requireBrowserHandoffBootstrap(request *http.Request) error {
	// Intent: Make the DataTracker handoff creator an explicitly
	// server-to-server endpoint: only the protected header authenticates it,
	// never a URL parameter or a loopback shortcut. Source: DI-sokor.
	if server.app.RemoteAccessEnabled() && server.app.ValidateRemoteAccessToken(request.Header.Get("X-Grid-Access-Token")) {
		return nil
	}
	if diagnosticErr := server.app.RecordAdmissionDiagnostic("browser-handoff", "bootstrap authorization denied"); diagnosticErr != nil {
		return fmt.Errorf("bootstrap authorization denied: %w", diagnosticErr)
	}
	return fmt.Errorf("bootstrap authorization denied")
}

func decodeJSONBody(writer http.ResponseWriter, request *http.Request, value any) error {
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return fmt.Errorf("unexpected trailing JSON")
	}
	return nil
}

func (server *Server) subscribeSync(documentID string) (chan struct{}, func()) {
	return server.subscribe(server.syncSubscribers, documentID)
}

func (server *Server) subscribeAwareness(documentID string) (chan struct{}, func()) {
	return server.subscribe(server.awarenessSubscribers, documentID)
}

func (server *Server) subscribe(index map[string]map[chan struct{}]struct{}, documentID string) (chan struct{}, func()) {
	channel := make(chan struct{}, 1)
	server.mu.Lock()
	if index[documentID] == nil {
		index[documentID] = map[chan struct{}]struct{}{}
	}
	index[documentID][channel] = struct{}{}
	server.mu.Unlock()
	return channel, func() {
		server.mu.Lock()
		subscribers := index[documentID]
		if subscribers != nil {
			delete(subscribers, channel)
			if len(subscribers) == 0 {
				delete(index, documentID)
			}
		}
		server.mu.Unlock()
		close(channel)
	}
}

func (server *Server) notifySyncSubscribers(documentID string) {
	server.notifySubscribers(server.syncSubscribers, documentID)
}

func (server *Server) notifyAwarenessSubscribers(documentID string) {
	server.notifySubscribers(server.awarenessSubscribers, documentID)
}

func (server *Server) notifySubscribers(index map[string]map[chan struct{}]struct{}, documentID string) {
	server.mu.Lock()
	subscribers := make([]chan struct{}, 0, len(index[documentID]))
	for channel := range index[documentID] {
		subscribers = append(subscribers, channel)
	}
	server.mu.Unlock()
	for _, channel := range subscribers {
		select {
		case channel <- struct{}{}:
		default:
		}
	}
}
