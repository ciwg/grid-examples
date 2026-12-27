package service_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/crdt"
	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/service"
	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/transport"
)

const emptyReplicaBase64 = "hW9Kg8HDZmEAdQEQUDnUuZsuTLOKK6EtAqSUwAF91ThR16b5XY1P61eTHXkwnJNTicqZ35V+jMImBQWmigYBAgMCEwIjBkACVgIHFQkhAiMCNAFCAlYCgAECfwB/AX8Bf8660dIGfwB/B38HY29udGVudH8AfwEBfwR/AH8AAA=="

func TestHeadlessBrowsersReplayOfflineEditsIntoAcceptedFeed(t *testing.T) {
	runHeadlessBrowserReconnectProof(t, false)
}

// Intent: Verify recovery from an older accepted snapshot after process and browser restart. Source: DI-mafan
func TestHeadlessBrowsersRecoverFromOlderSnapshotAfterRelayRestart(t *testing.T) {
	runHeadlessBrowserReconnectProof(t, true)
}

func runHeadlessBrowserReconnectProof(t *testing.T, restart bool) {
	t.Helper()
	if os.Getenv("GRID_EDITOR_RECONNECT_PROOF") != "1" {
		t.Skip("set GRID_EDITOR_RECONNECT_PROOF=1 to run the browser reconnect regression")
	}
	chromePath, err := exec.LookPath("google-chrome")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	app := newLifecycleApp(t, filepath.Join(root, "relay"))
	const initial = "Shared paragraph\nAlice section\nBob section\n"
	document, created, err := app.CreateDocument(service.DocumentCreateRequest{
		Title: "Reconnect proof", Format: "markdown", Content: []byte(initial),
	})
	if err != nil || !created {
		t.Fatalf("create test document: created=%t err=%v", created, err)
	}
	server := httptest.NewServer(service.NewServer(app).Handler())
	t.Cleanup(server.Close)

	const editorView = `document.querySelector("#editor .cm-content")?.cmTile?.root?.view`
	const editorText = editorView + `?.state.doc.toString()`
	holdCheckedSnapshot := false
	run := func(ctx context.Context, actions ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, actions...); err != nil {
			t.Fatal(err)
		}
	}
	open := func(profile, participant, expectedText string) (context.Context, func()) {
		t.Helper()
		allocator, cancelAllocator := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:],
			chromedp.ExecPath(chromePath), chromedp.UserDataDir(filepath.Join(root, profile)),
			chromedp.Flag("headless", true), chromedp.Flag("no-sandbox", true),
		)...)
		browser, cancelBrowser := chromedp.NewContext(allocator)
		ctx, cancelTimeout := context.WithTimeout(browser, 45*time.Second)
		closeBrowser := sync.OnceFunc(func() {
			if err := chromedp.Cancel(ctx); err != nil {
				t.Errorf("close %s: %v", profile, err)
			}
			cancelTimeout()
			cancelBrowser()
			cancelAllocator()
		})
		t.Cleanup(closeBrowser)
		participantJSON, err := json.Marshal(participant)
		if err != nil {
			t.Fatal(err)
		}
		// Track the actual connections so offline mode cannot leave a live
		// DataChannel carrying edits after HTTP has been disconnected.
		run(ctx, chromedp.ActionFunc(func(ctx context.Context) error {
			_, err := page.AddScriptToEvaluateOnNewDocument(`
sessionStorage.setItem("grid-editor-participant-id", ` + string(participantJSON) + `);
window.reconnectProofPeers = [];
window.reconnectProofSyncCursors = [];
window.reconnectProofSnapshotWrites = 0;
window.reconnectProofHoldCheckedSnapshot = ` + strconv.FormatBool(holdCheckedSnapshot) + `;
const originalFetch = window.fetch;
window.fetch = (input, options) => {
  if (typeof input === "string") {
    const url = new URL(input, location.href);
    if (url.pathname.endsWith("/webrtc-offer") && JSON.parse(options.body).channel === "sync") {
      window.reconnectProofSyncCursors.push(Number(url.searchParams.get("since")));
    }
    if (url.pathname.endsWith("/snapshot") && options?.method === "POST") {
      // Intent: Preserve the deliberately older restart fixture while allowing
      // its assertions to catch unexpected cursorless writes. Source: DI-mafan; DI-tonad.
      if (window.reconnectProofHoldCheckedSnapshot && Object.hasOwn(JSON.parse(options.body), "applied_cursor")) {
        return Promise.resolve(new Response(null, { status: 409 }));
      }
      window.reconnectProofSnapshotWrites++;
      return originalFetch(input, options).finally(() => window.reconnectProofSnapshotWrites--);
    }
  }
  return originalFetch(input, options);
};
window.RTCPeerConnection = new Proxy(window.RTCPeerConnection, {
  construct(target, args, receiver) {
    const peer = Reflect.construct(target, args, receiver);
    window.reconnectProofPeers.push(peer);
    return peer;
  },
});`).Do(ctx)
			return err
		}), chromedp.Navigate(server.URL+"/?doc="+document.DocumentID),
			chromedp.Poll(`document.querySelector("#transport-mode")?.textContent.includes("browser sync: webrtc") &&
window.reconnectProofPeers.some(peer => peer.connectionState === "connected")`, nil))
		if err := chromedp.Run(ctx, chromedp.PollFunction(`expected => `+editorText+` === expected`, nil,
			chromedp.WithPollingArgs(expectedText), chromedp.WithPollingTimeout(8*time.Second))); err != nil {
			var actual string
			var cursors []uint64
			run(ctx, chromedp.Evaluate(editorText, &actual), chromedp.Evaluate(`window.reconnectProofSyncCursors`, &cursors))
			t.Fatalf("%s text=%q, want %q (sync cursors %v): %v", profile, actual, expectedText, cursors, err)
		}
		return ctx, closeBrowser
	}
	a, closeAlice := open("chrome-a", "reconnect-alice", initial)
	b, closeBob := open("chrome-b", "reconnect-bob", initial)
	appendToLines := func(ctx context.Context, shared, section string, line int) {
		t.Helper()
		run(ctx, chromedp.PollFunction(`(viewSelector, shared, section, line) => {
  const view = document.querySelector(viewSelector).cmTile.root.view;
  view.dispatch({changes: {from: view.state.doc.line(1).to, insert: shared}, userEvent: "input.type"});
  if (section) {
    view.dispatch({changes: {from: view.state.doc.line(line).to, insert: section}, userEvent: "input.type"});
  }
  return true;
}`, nil, chromedp.WithPollingArgs("#editor .cm-content", shared, section, line)))
	}
	appendToLines(a, " A-ONLINE", "", 2)
	run(b, chromedp.Poll(editorText+`?.includes("A-ONLINE")`, nil))
	appendToLines(b, " B-ONLINE", "", 3)
	run(a, chromedp.Poll(editorText+`?.includes("B-ONLINE")`, nil))
	bobAccepted := func() int {
		count := 0
		for _, record := range app.SyncFeed(document.DocumentID, 0, 256).Messages {
			if record.ParticipantID == "reconnect-bob" {
				count++
			}
		}
		return count
	}
	beforeOffline := bobAccepted()
	if beforeOffline != 1 {
		t.Fatalf("online fixture accepted %d Bob changes, want one", beforeOffline)
	}

	var olderSnapshot service.RelayState
	if restart {
		holdCheckedSnapshot = true
		// Wait for the online prefix's snapshot writes to settle before
		// measuring the cursor that recovery must preserve.
		for _, browser := range []context.Context{a, b} {
			run(browser, chromedp.Evaluate(`window.reconnectProofHoldCheckedSnapshot = true`, nil),
				chromedp.Poll(`window.reconnectProofSnapshotWrites === 0`, nil))
		}
		olderSnapshot = app.State(document.DocumentID)
		onlineText := "Shared paragraph A-ONLINE B-ONLINE\nAlice section\nBob section\n"
		if !olderSnapshot.SnapshotPresent || olderSnapshot.SnapshotOffset == 0 ||
			olderSnapshot.TextBase64 != base64.StdEncoding.EncodeToString([]byte(onlineText)) {
			t.Fatalf("fixture needs the persisted online prefix: offset=%d present=%t", olderSnapshot.SnapshotOffset, olderSnapshot.SnapshotPresent)
		}
		// Keep Alice online and send her concurrent edits through recovery so
		// neither browser can attach a snapshot to the recovery submissions.
		run(a, chromedp.Evaluate(`window.reconnectProofPeers.forEach(peer => peer.close())`, nil))
	}
	run(b, network.EmulateNetworkConditions(true, 0, -1, -1),
		chromedp.Evaluate(`window.reconnectProofPeers.forEach(peer => peer.close())`, nil),
		chromedp.Poll(`!navigator.onLine && window.reconnectProofPeers.every(peer => peer.connectionState === "closed")`, nil))
	appendToLines(a, " A-SAME", " A-SEPARATE", 2)
	appendToLines(b, " B-SAME", " B-SEPARATE", 3)
	run(b, chromedp.Poll(editorText+`?.includes("B-SAME") && `+editorText+`?.includes("B-SEPARATE")`, nil))
	if records := bobAccepted(); records != beforeOffline {
		t.Fatalf("offline fixture leaked a change to the relay: before=%d during=%d", beforeOffline, records)
	}
	run(b, network.EmulateNetworkConditions(false, 0, -1, -1), chromedp.Poll(`navigator.onLine`, nil))

	replay := func(feed service.SyncFeed) string {
		t.Helper()
		input, err := json.Marshal(feed)
		if err != nil {
			t.Fatal(err)
		}
		// Rebuild exclusively from accepted change bytes. A current relay or
		// browser snapshot can contain text that never reached this feed.
		command := exec.Command("node", "-e", `
const Automerge = require("@automerge/automerge");
const feed = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
let doc = Automerge.load(Buffer.from(process.argv[1], "base64"));
for (const record of feed.messages) {
  [doc] = Automerge.applyChanges(doc, [Buffer.from(record.message_base64, "base64")]);
}
process.stdout.write(doc.content?.toString() || "");`, emptyReplicaBase64)
		command.Dir = filepath.Join(repoRoot(t), "web")
		command.Stdin = bytes.NewReader(input)
		text, err := command.Output()
		if err != nil {
			t.Fatalf("replay accepted Automerge feed: %v", err)
		}
		return string(text)
	}
	allEdits := func(text string) bool {
		for _, marker := range []string{"A-ONLINE", "B-ONLINE", "A-SAME", "B-SAME", "A-SEPARATE", "B-SEPARATE"} {
			if !strings.Contains(text, marker) {
				return false
			}
		}
		return true
	}
	var aliceText, bobText, feedText string
	var feed service.SyncFeed
	lastReplayCount := -1
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(150 * time.Millisecond) {
		run(a, chromedp.Evaluate(editorText, &aliceText))
		run(b, chromedp.Evaluate(editorText, &bobText))
		feed = app.SyncFeed(document.DocumentID, 0, 256)
		if len(feed.Messages) != lastReplayCount {
			feedText = replay(feed)
			lastReplayCount = len(feed.Messages)
		}
		if allEdits(aliceText) && aliceText == bobText && aliceText == feedText {
			if records := bobAccepted(); records != beforeOffline+2 {
				t.Fatalf("relay accepted %d Bob changes, want %d", records, beforeOffline+2)
			}
			t.Logf("both browsers and %d accepted records agree: %q", len(feed.Messages), feedText)
			if restart {
				closeAlice()
				closeBob()
				server.Close()
				app = newLifecycleApp(t, filepath.Join(root, "relay"))
				server = httptest.NewServer(service.NewServer(app).Handler())
				t.Cleanup(server.Close)

				restartedSnapshot := app.State(document.DocumentID)
				restartedFeed := app.SyncFeed(document.DocumentID, 0, 256)
				suffix := app.SyncFeed(document.DocumentID, restartedSnapshot.SnapshotOffset, 256)
				if restartedSnapshot.SnapshotOffset != olderSnapshot.SnapshotOffset ||
					restartedSnapshot.ReplicaBase64 != olderSnapshot.ReplicaBase64 ||
					restartedSnapshot.TextBase64 != olderSnapshot.TextBase64 || len(suffix.Messages) == 0 {
					t.Fatalf("relay did not retain the older snapshot and accepted suffix: before=%d after=%d suffix=%d",
						olderSnapshot.SnapshotOffset, restartedSnapshot.SnapshotOffset, len(suffix.Messages))
				}
				if len(restartedFeed.Messages) != len(feed.Messages) || replay(restartedFeed) != feedText || bobAccepted() != beforeOffline+2 {
					t.Fatal("accepted feed after restart differs from the converged pre-restart feed")
				}
				freshBob, _ := open("chrome-fresh", "reconnect-bob", feedText)
				reopenedAlice, _ := open("chrome-a", "reconnect-alice", feedText)
				for _, browser := range []context.Context{freshBob, reopenedAlice} {
					var cursors []uint64
					run(browser, chromedp.Evaluate(`window.reconnectProofSyncCursors`, &cursors))
					if len(cursors) == 0 || cursors[0] != olderSnapshot.SnapshotOffset {
						t.Fatalf("reopened browser sync cursors=%v, want first cursor %d", cursors, olderSnapshot.SnapshotOffset)
					}
				}
				t.Logf("both reopened browsers started at snapshot cursor %d and recovered %d accepted suffix records",
					olderSnapshot.SnapshotOffset, len(suffix.Messages))
			}
			return
		}
	}
	if aliceText != bobText || !allEdits(aliceText) {
		t.Errorf("browser convergence failed: Alice=%q Bob=%q", aliceText, bobText)
	}
	if !allEdits(feedText) || feedText != aliceText || feedText != bobText {
		t.Errorf("accepted feed replay failed (%d records): %q", len(feed.Messages), feedText)
	}
}

func TestHeadlessBrowserFreshDocumentCompletesStartup(t *testing.T) {
	chromePath, err := exec.LookPath("google-chrome")
	if err != nil {
		t.Skip("google-chrome not available")
	}

	app, err := service.NewApp(filepath.Join(t.TempDir(), "relay"))
	if err != nil {
		t.Fatalf("new app: %v", err)
	}
	server := newBrowserProbeServer(t, app)
	defer server.Close()

	dom := runHeadlessBrowser(t, chromePath, server.URL, "fresh-empty-document")
	for _, marker := range []string{
		"browser sync: webrtc",
		`id="status" class="status-pill status-ready"`,
		`data-language="markdown"`,
	} {
		if !strings.Contains(dom, marker) {
			t.Fatalf("fresh document startup missing %q\n%s", marker, dom)
		}
	}
}

func TestHeadlessBrowserEditorEditPersistsDocument(t *testing.T) {
	chromePath, err := exec.LookPath("google-chrome")
	if err != nil {
		t.Skip("google-chrome not available")
	}

	app, err := service.NewApp(filepath.Join(t.TempDir(), "relay"))
	if err != nil {
		t.Fatalf("new app: %v", err)
	}
	const documentID = "browser-editor-proof"
	const editedText = "# Browser editor proof\n\nThis text came from CodeMirror."
	server := newBrowserProbeServer(t, app, browserProbeOptions{editorText: editedText})
	defer server.Close()

	dom := runHeadlessBrowser(t, chromePath, server.URL, documentID)
	if !strings.Contains(dom, "This text came from CodeMirror.") {
		t.Fatalf("rendered CodeMirror document missing edit\n%s", dom)
	}

	state := app.State(documentID)
	persisted, err := base64.StdEncoding.DecodeString(state.TextBase64)
	if err != nil {
		t.Fatalf("decode persisted document: %v", err)
	}
	if string(persisted) != editedText {
		t.Fatalf("persisted document = %q, want %q", string(persisted), editedText)
	}
}

func TestHeadlessBrowserOpensImportedDocumentFromFreshProfile(t *testing.T) {
	chromePath, err := exec.LookPath("google-chrome")
	if err != nil {
		t.Skip("google-chrome not available")
	}
	app := newLifecycleApp(t, t.TempDir())
	minutes := []byte("# Imported meeting minutes\n\n- collaborative update\n")
	document, created, err := app.CreateDocument(service.DocumentCreateRequest{Title: "Imported meeting minutes", Format: "markdown", Content: minutes})
	if err != nil || !created {
		t.Fatalf("create imported document created=%t err=%v", created, err)
	}
	server := httptest.NewServer(service.NewServer(app).Handler())
	defer server.Close()
	snapshot := runHeadlessBrowserSnapshot(t, chromePath, server.URL, document.DocumentID)
	if snapshot.EditorText != string(minutes) {
		t.Fatalf("fresh browser imported text = %q, want %q\n%s", snapshot.EditorText, minutes, snapshot.HTML)
	}
}

func TestHeadlessBrowserEditsImportedDocumentAfterReviewSnapshot(t *testing.T) {
	chromePath, err := exec.LookPath("google-chrome")
	if err != nil {
		t.Skip("google-chrome not available")
	}
	app := newLifecycleApp(t, t.TempDir())
	minutes := []byte("# Imported meeting minutes\n\n- original reviewed text\n")
	document, created, err := app.CreateDocument(service.DocumentCreateRequest{Title: "Imported meeting minutes", Format: "markdown", Content: minutes})
	if err != nil || !created {
		t.Fatalf("create imported document created=%t err=%v", created, err)
	}
	review, err := app.CreateReviewSnapshot(document.DocumentID, "Reviewed minutes")
	if err != nil {
		t.Fatalf("create review snapshot: %v", err)
	}
	updated := "# Imported meeting minutes\n\n- later live browser edit\n"
	server := newBrowserProbeServer(t, app, browserProbeOptions{editorText: updated, participantID: "browser-editor", displayName: "Browser Editor", color: "#1d6fd6"})
	defer server.Close()
	snapshot := runHeadlessBrowserSnapshot(t, chromePath, server.URL, document.DocumentID)
	assertBrowserSnapshot(t, snapshot, updated, "Browser Editor", "#1d6fd6")
	waitForPersistedBrowserText(t, app, document.DocumentID, updated)
	exported, err := app.ExportReviewSnapshot(review.SnapshotID, "markdown")
	if err != nil {
		t.Fatalf("export reviewed snapshot: %v", err)
	}
	if string(exported) != string(minutes) {
		t.Fatalf("reviewed snapshot changed after browser edit: %q, want %q", exported, minutes)
	}
}

func TestHeadlessBrowserOpensImportedDocumentAfterDirectDTLSDelivery(t *testing.T) {
	chromePath, err := exec.LookPath("google-chrome")
	if err != nil {
		t.Skip("google-chrome not available")
	}
	rootA := filepath.Join(t.TempDir(), "node-a")
	rootB := filepath.Join(t.TempDir(), "node-b")
	identityA, err := transport.LoadOrCreateDTLSIdentity(filepath.Join(rootA, "dtls", "certificate.pem"), filepath.Join(rootA, "dtls", "private-key.pem"))
	if err != nil {
		t.Fatalf("load node a identity: %v", err)
	}
	identityB, err := transport.LoadOrCreateDTLSIdentity(filepath.Join(rootB, "dtls", "certificate.pem"), filepath.Join(rootB, "dtls", "private-key.pem"))
	if err != nil {
		t.Fatalf("load node b identity: %v", err)
	}
	appA := newLifecycleApp(t, rootA)
	appB := newLifecycleApp(t, rootB)
	endpointA := freeUDPAddress(t)
	endpointB := freeUDPAddress(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := appB.StartDTLSPeerDelivery(ctx, service.DTLSPeerConfig{ListenEndpoint: endpointB, Peers: []service.DTLSPeerInvite{{Endpoint: endpointA, CertificateBase64: base64.StdEncoding.EncodeToString(identityA.DER), CertificateFingerprint: identityA.Fingerprint}}}); err != nil {
		t.Fatalf("start node b direct DTLS: %v", err)
	}
	if _, err := appA.StartDTLSPeerDelivery(ctx, service.DTLSPeerConfig{ListenEndpoint: endpointA, Peers: []service.DTLSPeerInvite{{Endpoint: endpointB, CertificateBase64: base64.StdEncoding.EncodeToString(identityB.DER), CertificateFingerprint: identityB.Fingerprint}}}); err != nil {
		t.Fatalf("start node a direct DTLS: %v", err)
	}
	minutes := []byte("# Imported meeting minutes\n\n- delivered through direct DTLS\n")
	document, created, err := appA.CreateDocument(service.DocumentCreateRequest{Title: "Imported meeting minutes", Format: "markdown", Content: minutes})
	if err != nil || !created {
		t.Fatalf("create imported document created=%t err=%v", created, err)
	}
	review, err := appA.CreateReviewSnapshot(document.DocumentID, "Reviewed before collaboration")
	if err != nil {
		t.Fatalf("create review snapshot: %v", err)
	}
	waitForBrowserSyncMessageCount(t, appB, document.DocumentID, 1)
	serverB := httptest.NewServer(service.NewServer(appB).Handler())
	defer serverB.Close()
	snapshot := runHeadlessBrowserSnapshot(t, chromePath, serverB.URL, document.DocumentID)
	if snapshot.EditorText != string(minutes) {
		t.Fatalf("receiving browser imported text = %q, want %q\n%s", snapshot.EditorText, minutes, snapshot.HTML)
	}
	updated := "# Imported meeting minutes\n\n- node B edited after review\n"
	serverBEdit := newBrowserProbeServer(t, appB, browserProbeOptions{editorText: updated, participantID: "browser-b", displayName: "Browser B", color: "#d66f1d"})
	defer serverBEdit.Close()
	updatedSnapshot := runHeadlessBrowserSnapshot(t, chromePath, serverBEdit.URL, document.DocumentID)
	assertBrowserSnapshot(t, updatedSnapshot, updated, "Browser B", "#d66f1d")
	waitForBrowserSyncMessageCount(t, appA, document.DocumentID, 2)
	exported, err := appA.ExportReviewSnapshot(review.SnapshotID, "markdown")
	if err != nil {
		t.Fatalf("export review snapshot: %v", err)
	}
	if string(exported) != string(minutes) {
		t.Fatalf("direct-DTLS edit changed reviewed snapshot: %q, want %q", exported, minutes)
	}
}

func TestNeovimSidecarOpensImportedDocumentAfterDirectDTLSDelivery(t *testing.T) {
	rootA := filepath.Join(t.TempDir(), "node-a")
	rootB := filepath.Join(t.TempDir(), "node-b")
	identityA, err := transport.LoadOrCreateDTLSIdentity(filepath.Join(rootA, "dtls", "certificate.pem"), filepath.Join(rootA, "dtls", "private-key.pem"))
	if err != nil {
		t.Fatalf("load node a identity: %v", err)
	}
	identityB, err := transport.LoadOrCreateDTLSIdentity(filepath.Join(rootB, "dtls", "certificate.pem"), filepath.Join(rootB, "dtls", "private-key.pem"))
	if err != nil {
		t.Fatalf("load node b identity: %v", err)
	}
	appA := newLifecycleApp(t, rootA)
	appB := newLifecycleApp(t, rootB)
	endpointA := freeUDPAddress(t)
	endpointB := freeUDPAddress(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := appB.StartDTLSPeerDelivery(ctx, service.DTLSPeerConfig{ListenEndpoint: endpointB, Peers: []service.DTLSPeerInvite{{Endpoint: endpointA, CertificateBase64: base64.StdEncoding.EncodeToString(identityA.DER), CertificateFingerprint: identityA.Fingerprint}}}); err != nil {
		t.Fatalf("start node b direct DTLS: %v", err)
	}
	if _, err := appA.StartDTLSPeerDelivery(ctx, service.DTLSPeerConfig{ListenEndpoint: endpointA, Peers: []service.DTLSPeerInvite{{Endpoint: endpointB, CertificateBase64: base64.StdEncoding.EncodeToString(identityB.DER), CertificateFingerprint: identityB.Fingerprint}}}); err != nil {
		t.Fatalf("start node a direct DTLS: %v", err)
	}
	minutes := []byte("# Imported meeting minutes\n\n- opened by Neovim after direct DTLS delivery\n")
	document, created, err := appA.CreateDocument(service.DocumentCreateRequest{Title: "Imported meeting minutes", Format: "markdown", Content: minutes})
	if err != nil || !created {
		t.Fatalf("create imported document created=%t err=%v", created, err)
	}
	waitForBrowserSyncMessageCount(t, appB, document.DocumentID, 1)
	serverB := httptest.NewServer(service.NewServer(appB).Handler())
	defer serverB.Close()
	repo := repoRoot(t)
	sidecar := startJSONProcess(t, repo, "node", filepath.Join(repo, "cmd", "grid-nvim-sidecar", "helper.bundle.cjs"), "--relay", serverB.URL)
	defer sidecar.Close()
	sidecar.WaitForType(t, "info")
	sidecar.Send(t, map[string]any{"type": "connect", "relay_url": serverB.URL, "participant_id": "nvim-b", "display_name": "Neovim B", "color": "#d66f1d"})
	sidecar.WaitForType(t, "connected")
	sidecar.Send(t, map[string]any{"type": "open", "doc_id": document.DocumentID})
	sidecar.WaitForType(t, "opened")
	sidecar.Send(t, map[string]any{"type": "get_state"})
	sidecar.WaitForMessage(t, func(message map[string]any) bool {
		return stringField(t, message, "type") == "state" && stringField(t, message, "content") == string(minutes)
	})
}

func TestHeadlessBrowserEditorsConvergeThroughDirectDTLS(t *testing.T) {
	chromePath, err := exec.LookPath("google-chrome")
	if err != nil {
		t.Skip("google-chrome not available")
	}

	rootA := filepath.Join(t.TempDir(), "node-a")
	rootB := filepath.Join(t.TempDir(), "node-b")
	identityA, err := transport.LoadOrCreateDTLSIdentity(filepath.Join(rootA, "dtls", "certificate.pem"), filepath.Join(rootA, "dtls", "private-key.pem"))
	if err != nil {
		t.Fatalf("load node a identity: %v", err)
	}
	identityB, err := transport.LoadOrCreateDTLSIdentity(filepath.Join(rootB, "dtls", "certificate.pem"), filepath.Join(rootB, "dtls", "private-key.pem"))
	if err != nil {
		t.Fatalf("load node b identity: %v", err)
	}
	appA, err := service.NewApp(rootA)
	if err != nil {
		t.Fatalf("new node a: %v", err)
	}
	appB, err := service.NewApp(rootB)
	if err != nil {
		t.Fatalf("new node b: %v", err)
	}

	endpointA := freeUDPAddress(t)
	endpointB := freeUDPAddress(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := appB.StartDTLSPeerDelivery(ctx, service.DTLSPeerConfig{
		ListenEndpoint: endpointB,
		Peers: []service.DTLSPeerInvite{{
			Endpoint:               endpointA,
			CertificateBase64:      base64.StdEncoding.EncodeToString(identityA.DER),
			CertificateFingerprint: identityA.Fingerprint,
		}},
	}); err != nil {
		t.Fatalf("start node b dtls: %v", err)
	}
	if _, err := appA.StartDTLSPeerDelivery(ctx, service.DTLSPeerConfig{
		ListenEndpoint: endpointA,
		Peers: []service.DTLSPeerInvite{{
			Endpoint:               endpointB,
			CertificateBase64:      base64.StdEncoding.EncodeToString(identityB.DER),
			CertificateFingerprint: identityB.Fingerprint,
		}},
	}); err != nil {
		t.Fatalf("start node a dtls: %v", err)
	}

	const documentID = "real-browser-direct-dtls"
	const textFromA = "# Browser A\n\nThis edit crossed direct DTLS."
	serverA := newBrowserProbeServer(t, appA, browserProbeOptions{editorText: textFromA, participantID: "browser-alice", displayName: "Browser Alice", color: "#1d6fd6"})
	defer serverA.Close()
	snapshotA := runHeadlessBrowserSnapshot(t, chromePath, serverA.URL, documentID)
	assertBrowserSnapshot(t, snapshotA, textFromA, "Browser Alice", "#1d6fd6")
	waitForPersistedBrowserText(t, appA, documentID, textFromA)
	waitForBrowserSyncMessageCount(t, appB, documentID, 1)

	serverB := newBrowserProbeServer(t, appB, browserProbeOptions{participantID: "browser-bob", displayName: "Browser Bob", color: "#d66f1d"})
	defer serverB.Close()
	snapshotB := runHeadlessBrowserSnapshot(t, chromePath, serverB.URL, documentID)
	assertBrowserSnapshot(t, snapshotB, textFromA, "Browser Bob", "#d66f1d")
	if !strings.Contains(snapshotB.PeerBadgesHTML, "Browser Alice") || !strings.Contains(snapshotB.PeerBadgesHTML, "#1d6fd6") {
		t.Fatalf("browser b did not render Browser Alice's blue presence\n%s", snapshotB.HTML)
	}

	const textFromB = "# Browser B\n\nThis edit returned through direct DTLS."
	serverBEdit := newBrowserProbeServer(t, appB, browserProbeOptions{editorText: textFromB, participantID: "browser-bob", displayName: "Browser Bob", color: "#d66f1d"})
	defer serverBEdit.Close()
	snapshotBEdit := runHeadlessBrowserSnapshot(t, chromePath, serverBEdit.URL, documentID)
	assertBrowserSnapshot(t, snapshotBEdit, textFromB, "Browser Bob", "#d66f1d")
	waitForPersistedBrowserText(t, appB, documentID, textFromB)
	waitForBrowserSyncMessageCount(t, appA, documentID, 2)

	serverAFinal := newBrowserProbeServer(t, appA, browserProbeOptions{participantID: "browser-alice", displayName: "Browser Alice", color: "#1d6fd6"})
	defer serverAFinal.Close()
	snapshotAFinal := runHeadlessBrowserSnapshot(t, chromePath, serverAFinal.URL, documentID)
	assertBrowserSnapshot(t, snapshotAFinal, textFromB, "Browser Alice", "#1d6fd6")
	// Intent: A browser that applies a direct-DTLS peer edit must refresh its
	// durable node snapshot, not merely render the new text until reload.
	// Source: DI-pirov.
	waitForPersistedBrowserText(t, appA, documentID, textFromB)
	if !strings.Contains(snapshotAFinal.PeerBadgesHTML, "Browser Bob") || !strings.Contains(snapshotAFinal.PeerBadgesHTML, "#d66f1d") {
		t.Fatalf("browser a did not render Browser Bob's orange presence\n%s", snapshotAFinal.HTML)
	}
}

func TestHeadlessBrowserAndNeovimConvergeThroughDirectDTLS(t *testing.T) {
	chromePath, err := exec.LookPath("google-chrome")
	if err != nil {
		t.Skip("google-chrome not available")
	}

	rootA := filepath.Join(t.TempDir(), "node-a")
	rootB := filepath.Join(t.TempDir(), "node-b")
	identityA, err := transport.LoadOrCreateDTLSIdentity(filepath.Join(rootA, "dtls", "certificate.pem"), filepath.Join(rootA, "dtls", "private-key.pem"))
	if err != nil {
		t.Fatalf("load node a identity: %v", err)
	}
	identityB, err := transport.LoadOrCreateDTLSIdentity(filepath.Join(rootB, "dtls", "certificate.pem"), filepath.Join(rootB, "dtls", "private-key.pem"))
	if err != nil {
		t.Fatalf("load node b identity: %v", err)
	}
	appA, err := service.NewApp(rootA)
	if err != nil {
		t.Fatalf("new node a: %v", err)
	}
	appB, err := service.NewApp(rootB)
	if err != nil {
		t.Fatalf("new node b: %v", err)
	}
	endpointA := freeUDPAddress(t)
	endpointB := freeUDPAddress(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := appB.StartDTLSPeerDelivery(ctx, service.DTLSPeerConfig{ListenEndpoint: endpointB, Peers: []service.DTLSPeerInvite{{Endpoint: endpointA, CertificateBase64: base64.StdEncoding.EncodeToString(identityA.DER), CertificateFingerprint: identityA.Fingerprint}}}); err != nil {
		t.Fatalf("start node b dtls: %v", err)
	}
	if _, err := appA.StartDTLSPeerDelivery(ctx, service.DTLSPeerConfig{ListenEndpoint: endpointA, Peers: []service.DTLSPeerInvite{{Endpoint: endpointB, CertificateBase64: base64.StdEncoding.EncodeToString(identityB.DER), CertificateFingerprint: identityB.Fingerprint}}}); err != nil {
		t.Fatalf("start node a dtls: %v", err)
	}
	serverA := newBrowserProbeServer(t, appA, browserProbeOptions{editorText: "browser to neovim over direct dtls", participantID: "browser-alice", displayName: "Browser Alice", color: "#1d6fd6"})
	defer serverA.Close()
	serverB := httptest.NewUnstartedServer(service.NewServer(appB).Handler())
	serverB.Listener = listenTCP4OrSkip(t)
	serverB.Start()
	defer serverB.Close()

	repo := repoRoot(t)
	sidecar := startJSONProcess(t, repo, "node", filepath.Join(repo, "cmd", "grid-nvim-sidecar", "helper.bundle.cjs"), "--relay", serverB.URL)
	defer sidecar.Close()
	sidecar.WaitForType(t, "info")
	sidecar.Send(t, map[string]any{"type": "connect", "relay_url": serverB.URL, "participant_id": "nvim-b", "display_name": "Neovim B", "color": "#d66f1d"})
	sidecar.WaitForType(t, "connected")
	sidecar.Send(t, map[string]any{"type": "open", "doc_id": "real-browser-neovim-dtls"})
	sidecar.WaitForType(t, "opened")

	runHeadlessBrowser(t, chromePath, serverA.URL, "real-browser-neovim-dtls")
	waitForBrowserSyncMessageCount(t, appB, "real-browser-neovim-dtls", 1)
	sidecar.WaitForMessage(t, func(message map[string]any) bool {
		return stringField(t, message, "type") == "changed" && stringField(t, message, "content") == "browser to neovim over direct dtls"
	})

	const textFromNeovim = "neovim to browser over direct dtls"
	sidecar.Send(t, map[string]any{"type": "set_text", "content": textFromNeovim})
	sidecar.Send(t, map[string]any{"type": "get_state"})
	sidecar.WaitForMessage(t, func(message map[string]any) bool {
		return stringField(t, message, "type") == "state" && stringField(t, message, "content") == textFromNeovim
	})
	sidecar.WaitForType(t, "sync-posted")
	waitForBrowserSyncMessageCount(t, appB, "real-browser-neovim-dtls", 2)
	waitForBrowserSyncMessageCount(t, appA, "real-browser-neovim-dtls", 2)
	serverAFinal := newBrowserProbeServer(t, appA, browserProbeOptions{participantID: "browser-alice", displayName: "Browser Alice", color: "#1d6fd6"})
	defer serverAFinal.Close()
	if dom := runHeadlessBrowser(t, chromePath, serverAFinal.URL, "real-browser-neovim-dtls"); !strings.Contains(dom, textFromNeovim) {
		t.Fatalf("browser did not render Neovim's direct-DTLS edit\n%s", dom)
	}
}

func TestHeadlessBrowserRecoversNeovimEditAfterDirectDTLSRestart(t *testing.T) {
	const documentID = "real-browser-neovim-restart"
	const initialText = "browser to neovim before restart"
	const finalText = "neovim to browser after restart"
	const restartRootEnv = "GRID_EDITOR_NVIM_RECOVERY_NODE_ROOT"
	if root := os.Getenv(restartRootEnv); root != "" {
		runNeovimRecoveryNode(t, root, documentID)
		return
	}
	chromePath, err := exec.LookPath("google-chrome")
	if err != nil {
		t.Skip("google-chrome not available")
	}
	repo := repoRoot(t)
	rootA, rootB := filepath.Join(t.TempDir(), "node-a"), filepath.Join(t.TempDir(), "node-b")
	appA, appB := newLifecycleApp(t, rootA), newLifecycleApp(t, rootB)
	endpointA, endpointB := freeUDPAddress(t), freeUDPAddress(t)
	peerInvite := func(root, endpoint string) service.DTLSPeerInvite {
		t.Helper()
		identity, err := transport.LoadOrCreateDTLSIdentity(filepath.Join(root, "dtls", "certificate.pem"), filepath.Join(root, "dtls", "private-key.pem"))
		if err != nil {
			t.Fatalf("load identity for %s: %v", endpoint, err)
		}
		return service.DTLSPeerInvite{
			Endpoint: endpoint, CertificateBase64: base64.StdEncoding.EncodeToString(identity.DER), CertificateFingerprint: identity.Fingerprint,
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	nodeA, err := appA.StartDTLSPeerDelivery(ctx, service.DTLSPeerConfig{ListenEndpoint: endpointA, Peers: []service.DTLSPeerInvite{peerInvite(rootB, endpointB)}})
	if err != nil {
		t.Fatalf("start node A: %v", err)
	}
	nodeB, err := appB.StartDTLSPeerDelivery(ctx, service.DTLSPeerConfig{ListenEndpoint: endpointB, Peers: []service.DTLSPeerInvite{peerInvite(rootA, endpointA)}})
	if err != nil {
		t.Fatalf("start node B: %v", err)
	}
	serverA := newBrowserProbeServer(t, appA, browserProbeOptions{editorText: initialText, participantID: "browser-alice"})
	defer serverA.Close()
	serverB := newBrowserProbeServer(t, appB)
	defer serverB.Close()
	sidecar := startJSONProcess(t, repo, "node", filepath.Join(repo, "cmd", "grid-nvim-sidecar", "helper.bundle.cjs"), "--relay", serverB.URL)
	defer sidecar.Close()
	sidecar.WaitForType(t, "info")
	sidecar.Send(t, map[string]any{"type": "connect", "relay_url": serverB.URL, "participant_id": "nvim-b"})
	sidecar.WaitForType(t, "connected")
	sidecar.Send(t, map[string]any{"type": "open", "doc_id": documentID})
	sidecar.WaitForType(t, "opened")
	runHeadlessBrowserSnapshot(t, chromePath, serverA.URL, documentID)
	waitForPersistedBrowserText(t, appA, documentID, initialText)
	sidecar.WaitForMessage(t, func(message map[string]any) bool {
		return stringField(t, message, "type") == "changed" && stringField(t, message, "content") == initialText
	})
	saved := appA.State(documentID)

	// Intent: Keep A's original browser closed and identify the return edit by
	// its accepted envelope before testing recovery from the older snapshot. Source: DI-pataz.
	sidecar.Send(t, map[string]any{"type": "set_text", "content": finalText})
	posted := sidecar.WaitForType(t, "sync-posted")
	record, ok := posted["record"].(map[string]any)
	if !ok {
		t.Fatalf("sidecar acceptance did not contain a record: %v", posted)
	}
	envelopeCID := stringField(t, record, "envelope_cid")
	changeBase64 := stringField(t, record, "message_base64")
	if envelopeCID == "" || changeBase64 == "" {
		t.Fatal("sidecar acceptance is missing the envelope CID or change bytes")
	}
	waitForBrowserSyncMessageCount(t, appA, documentID, 2)
	accepted := func(t *testing.T, records []crdt.SyncRecord) crdt.SyncRecord {
		t.Helper()
		var match crdt.SyncRecord
		count := 0
		for _, record := range records {
			if record.EnvelopeCID == envelopeCID {
				match = record
				count++
			}
		}
		if count != 1 || match.MessageBase64 != changeBase64 {
			t.Fatalf("accepted envelope %s: found %d matching CIDs, same change bytes=%t", envelopeCID, count, match.MessageBase64 == changeBase64)
		}
		return match
	}
	accepted(t, appB.SyncFeed(documentID, 0, 64).Messages)
	acceptedA := accepted(t, appA.SyncFeed(documentID, saved.SnapshotOffset, 64).Messages)

	sidecar.Close()
	serverA.Close()
	serverB.Close()
	cancel()
	waitForDTLSPeerShutdown(t, nodeA)
	waitForDTLSPeerShutdown(t, nodeB)
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("locate Go test executable: %v", err)
	}
	t.Setenv(restartRootEnv, rootA)
	restarted := startJSONProcess(t, repo, executable, "-test.run", "^TestHeadlessBrowserRecoversNeovimEditAfterDirectDTLSRestart$")
	defer restarted.Close()
	message := restarted.WaitForType(t, "reopened")
	encoded, err := json.Marshal(message)
	if err != nil {
		t.Fatalf("encode restarted node evidence: %v", err)
	}
	var recovered struct {
		URL    string
		State  service.RelayState
		Feed   []crdt.SyncRecord
		Suffix []crdt.SyncRecord
	}
	if err := json.Unmarshal(encoded, &recovered); err != nil {
		t.Fatalf("decode restarted node evidence: %v", err)
	}

	t.Run("snapshot_freshness", func(t *testing.T) {
		text, err := base64.StdEncoding.DecodeString(recovered.State.TextBase64)
		if err != nil {
			t.Fatalf("decode saved text: %v", err)
		}
		if !recovered.State.SnapshotPresent || string(text) != initialText ||
			recovered.State.SnapshotOffset != saved.SnapshotOffset || recovered.State.ReplicaBase64 != saved.ReplicaBase64 {
			t.Fatalf("older snapshot not reproduced: cursor %d, text %q", recovered.State.SnapshotOffset, text)
		}
		t.Logf("snapshot is stale at cursor %d: %q", recovered.State.SnapshotOffset, text)
	})
	t.Run("durable_replay", func(t *testing.T) {
		for _, records := range [][]crdt.SyncRecord{recovered.Feed, recovered.Suffix} {
			if match := accepted(t, records); match.Offset != acceptedA.Offset {
				t.Fatalf("accepted envelope %s moved from offset %d to %d", envelopeCID, acceptedA.Offset, match.Offset)
			}
		}
		// Intent: Compare the saved replica and its durable suffix with an independent
		// full-feed replay before any browser can refresh A's snapshot. Source: DI-pataz.
		command := exec.Command("node", "-e", `
const Automerge = require("@automerge/automerge");
const { State, Feed, Suffix } = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
function replay(replica, records) {
  let doc = Automerge.load(Buffer.from(replica, "base64"));
  for (const record of records) {
    [doc] = Automerge.applyChanges(doc, [Buffer.from(record.message_base64, "base64")]);
  }
  return { text: doc.content?.toString() || "", heads: Automerge.getHeads(doc).sort() };
}
const expected = replay(process.argv[1], Feed);
const recovered = replay(State.replica_base64, Suffix);
if (expected.text !== process.argv[2] || JSON.stringify(recovered) !== JSON.stringify(expected)) {
  throw new Error(JSON.stringify({ expected, recovered }));
}
process.stdout.write(recovered.text);`, emptyReplicaBase64, finalText)
		command.Dir = filepath.Join(repo, "web")
		command.Stdin = bytes.NewReader(encoded)
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("replay accepted records from disk: %v: %s", err, output)
		}
		t.Logf("snapshot cursor %d plus %d accepted records recovered %q; exact Neovim envelope %s retained at offset %d",
			recovered.State.SnapshotOffset, len(recovered.Suffix), output, envelopeCID, acceptedA.Offset)
	})
	t.Run("fresh_browser_rendering", func(t *testing.T) {
		snapshot := runHeadlessBrowserSnapshot(t, chromePath, recovered.URL, documentID)
		if snapshot.EditorText != finalText {
			t.Fatalf("fresh browser text = %q, want %q", snapshot.EditorText, finalText)
		}
		t.Logf("fresh browser rendered %q with node B offline", snapshot.EditorText)
	})
}

func runNeovimRecoveryNode(t *testing.T, root, documentID string) {
	t.Helper()
	app := newLifecycleApp(t, root)
	server := newBrowserProbeServer(t, app, browserProbeOptions{participantID: "browser-reopened"})
	defer server.Close()
	state := app.State(documentID)
	readFeed := func(cursor uint64) []crdt.SyncRecord {
		var records []crdt.SyncRecord
		for {
			// Intent: Use the snapshot's inclusive next-record cursor and check
			// pagination rather than relying on consecutive global offsets. Source: DI-pataz.
			page := app.SyncFeed(documentID, cursor, 1)
			if len(page.Messages) == 0 {
				return records
			}
			records = append(records, page.Messages...)
			if page.NextOffset <= cursor {
				t.Fatalf("durable feed cursor did not advance: %d -> %d", cursor, page.NextOffset)
			}
			cursor = page.NextOffset
		}
	}
	if err := json.NewEncoder(os.Stdout).Encode(map[string]any{
		"type": "reopened", "URL": server.URL, "State": state, "Feed": readFeed(0), "Suffix": readFeed(state.SnapshotOffset),
	}); err != nil {
		t.Fatalf("send restarted node evidence: %v", err)
	}
	if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
		t.Fatalf("wait for recovery test to close: %v", err)
	}
}

func TestHeadlessBrowserUpdatesStatusWhenPeerReplicaChanges(t *testing.T) {
	chrome, err := exec.LookPath("google-chrome")
	if err != nil {
		t.Skip("google-chrome not available")
	}
	app := newLifecycleApp(t, t.TempDir())
	current, _, err := app.CreateDocument(service.DocumentCreateRequest{
		Title: "Replica status proof", Format: "markdown", Content: []byte("Fictional current replica"),
	})
	if err != nil {
		t.Fatal(err)
	}
	older, _, err := app.CreateDocument(service.DocumentCreateRequest{
		Title: "Alternate replica for awareness", Format: "markdown", Content: []byte("Fictional stale replica"),
	})
	if err != nil {
		t.Fatal(err)
	}
	olderReplica := app.State(older.DocumentID).ReplicaBase64
	if len(olderReplica) < 16 {
		t.Fatal("stale fixture has no saved replica")
	}
	staleID := olderReplica[:16]
	server := httptest.NewServer(service.NewServer(app).Handler())
	defer server.Close()

	type statusSample struct {
		LocalID       string `json:"localID"`
		PeerID        string `json:"peerID"`
		Convergence   string `json:"convergence"`
		ConvergenceUI string `json:"convergenceUI"`
		Status        string `json:"status"`
		StatusUI      string `json:"statusUI"`
		Held          int    `json:"held"`
		Refreshes     int    `json:"refreshes"`
		Expired       int    `json:"expired"`
	}
	type phaseSample struct {
		name      string
		status    statusSample
		converged bool
	}
	var phases []phaseSample
	runHeadlessBrowserSnapshot(t, chrome, server.URL, current.DocumentID,
		chromedp.ActionFunc(func(ctx context.Context) (result error) {
			// Intent: Separate an awareness change from the real state refresh
			// that may subsequently repaint the main status. Release held
			// responses on exit, with a short per-response fallback. Source: DI-nison.
			const installProbe = `(() => {
				const originalFetch = window.fetch;
				const revision = document.querySelector("#revision");
				const probe = { pending: new Set(), held: 0, refreshes: 0, expired: 0 };
				const observer = new MutationObserver(() => { probe.refreshes++; });
				observer.observe(revision, { childList: true, subtree: true, characterData: true });
				window.fetch = function(input, options) {
					const url = new URL(input instanceof Request ? input.url : input, location.href);
					const method = options?.method ?? (input instanceof Request ? input.method : "GET");
					const response = originalFetch.call(window, input, options);
					if (method !== "GET" || !url.pathname.endsWith("/state")) return response;
					return response.then((value) => new Promise((resolve) => {
						const release = () => {
							clearTimeout(deadline);
							probe.pending.delete(release);
							resolve(value);
						};
						const deadline = setTimeout(() => { probe.expired++; release(); }, 5000);
						probe.pending.add(release);
						probe.held++;
					}));
				};
				probe.releaseOne = () => {
					const release = probe.pending.values().next().value;
					if (!release) return false;
					release();
					return true;
				};
				probe.stop = () => {
					window.fetch = originalFetch;
					for (const release of probe.pending) release();
					observer.disconnect();
				};
				window.replicaStatusProbe = probe;
				return document.querySelector("#content-cid").textContent.replace(/^local replica: /, "");
			})()`
			var currentID string
			if err := chromedp.Evaluate(installProbe, &currentID).Do(ctx); err != nil {
				return err
			}
			defer func() {
				result = errors.Join(result, chromedp.Evaluate("window.replicaStatusProbe.stop()", nil).Do(ctx))
			}()
			if currentID == "" || currentID == "-" || currentID == staleID {
				return fmt.Errorf("fixture did not establish distinct current and stale replica IDs: %q and %q", currentID, staleID)
			}
			publish := func(replicaID string) error {
				return app.UpdateAwareness(current.DocumentID, "fictional-status-peer", 0, 0, false,
					"Fictional peer", "#d66f1d", "browser", replicaID)
			}
			record := func(name, peerID string, heldAfter, refreshedAfter int, converged bool) (statusSample, error) {
				var sample statusSample
				err := chromedp.PollFunction(`(localID, peerID, heldAfter, refreshedAfter) => {
					const text = (id) => document.getElementById(id).textContent;
					const probe = window.replicaStatusProbe;
					if (text("content-cid") !== "local replica: " + localID ||
						text("peer-replica") !== "peer observed replica: " + peerID ||
						probe.held <= heldAfter || probe.refreshes <= refreshedAfter) return false;
					return {localID, peerID, convergence: text("convergence"),
						convergenceUI: document.getElementById("convergence").className,
						status: text("status"), statusUI: document.getElementById("status").className,
						held: probe.held, refreshes: probe.refreshes, expired: probe.expired};
				}`, &sample, chromedp.WithPollingArgs(currentID, peerID, heldAfter, refreshedAfter),
					chromedp.WithPollingTimeout(3*time.Second)).Do(ctx)
				if err != nil {
					return statusSample{}, fmt.Errorf("observe %s with peer %q: %w", name, peerID, err)
				}
				phases = append(phases, phaseSample{name: name, status: sample, converged: converged})
				t.Logf("%s: local=%q peer=%q convergence=%q (%s) main=%q (%s) held=%d refreshes=%d expired=%d",
					name, sample.LocalID, sample.PeerID, sample.Convergence, sample.ConvergenceUI,
					sample.Status, sample.StatusUI, sample.Held, sample.Refreshes, sample.Expired)
				return sample, nil
			}

			if err := publish(currentID); err != nil {
				return err
			}
			matching, err := record("matching before stale awareness", currentID, 0, -1, true)
			if err != nil {
				return err
			}
			if err := publish(staleID); err != nil {
				return err
			}
			stale, err := record("stale awareness before a refresh", staleID, -1, -1, false)
			if err != nil {
				return err
			}
			held, err := record("stale awareness while another refresh is held", staleID, stale.Held, -1, false)
			if err != nil {
				return err
			}
			var released bool
			if err := chromedp.Evaluate("window.replicaStatusProbe.releaseOne()", &released).Do(ctx); err != nil {
				return err
			}
			if !released {
				return errors.New("fixture had no held response to release")
			}
			refreshed, err := record("stale awareness after one released refresh", staleID, -1, held.Refreshes, false)
			if err != nil {
				return err
			}
			if err := publish(currentID); err != nil {
				return err
			}
			restored, err := record("matching awareness restored with refreshes held", currentID, -1, -1, true)
			if err != nil {
				return err
			}
			if stale.Refreshes != matching.Refreshes || held.Refreshes != matching.Refreshes ||
				refreshed.Refreshes != held.Refreshes+1 || restored.Refreshes != refreshed.Refreshes || restored.Expired != 0 {
				return errors.New("fixture did not isolate the awareness phases from document-state refreshes")
			}
			return nil
		}),
	)
	for _, phase := range phases {
		wantConvergence, wantStatus, wantClass := "not converged", "not converged", "status-error"
		if phase.converged {
			wantConvergence, wantStatus, wantClass = "converged with 1 peer", "ready", "status-ready"
		}
		if phase.status.Convergence != wantConvergence || phase.status.Status != wantStatus ||
			!strings.Contains(phase.status.ConvergenceUI, wantClass) || !strings.Contains(phase.status.StatusUI, wantClass) {
			t.Errorf("%s: want convergence=%q and main=%q with both classes containing %q", phase.name, wantConvergence, wantStatus, wantClass)
		}
	}
}

func TestHeadlessBrowserClearsAwarenessErrorAfterConfirmedRecovery(t *testing.T) {
	chrome, err := exec.LookPath("google-chrome")
	if err != nil {
		t.Skip("google-chrome not available")
	}
	app := newLifecycleApp(t, t.TempDir())
	document, _, err := app.CreateDocument(service.DocumentCreateRequest{
		Title: "Awareness recovery proof", Format: "markdown", Content: []byte("Fictional awareness recovery"),
	})
	if err != nil {
		t.Fatal(err)
	}
	var holdOldRead, failRead, failWrite, holdWrite atomic.Bool
	var awarenessReads atomic.Int32
	pollingStarted := make(chan struct{})
	oldReadStarted, oldReadRelease := make(chan struct{}), make(chan struct{})
	writeStarted, writeRelease := make(chan struct{}), make(chan struct{})
	releaseOldRead := sync.OnceFunc(func() { close(oldReadRelease) })
	releaseWrite := sync.OnceFunc(func() { close(writeRelease) })
	signalWrite := sync.OnceFunc(func() { close(writeStarted) })
	writeRejected := make(chan struct{}, 1)
	handler := service.NewServerWithBrowserTransport(app, "polling").Handler()
	path := "/api/local/documents/" + document.DocumentID + "/awareness"
	waitForRelease := func(writer http.ResponseWriter, request *http.Request, release <-chan struct{}) bool {
		timer := time.NewTimer(8 * time.Second)
		defer timer.Stop()
		select {
		case <-release:
			return true
		case <-request.Context().Done():
			return false
		case <-timer.C:
			http.Error(writer, "fixture response hold timed out", http.StatusGatewayTimeout)
			t.Error("fixture response hold timed out")
			return false
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		// Intent: Let the real polling transport see a newer failed read before
		// receiving the older successful response. Gate the successful write
		// separately so a local selection or read cannot stand in for it.
		// Source: DI-jofol.
		if request.URL.Path == path {
			switch request.Method {
			case http.MethodGet:
				if awarenessReads.Add(1) == 2 {
					close(pollingStarted)
				}
				if holdOldRead.Swap(false) {
					close(oldReadStarted)
					if waitForRelease(writer, request, oldReadRelease) {
						handler.ServeHTTP(writer, request)
					}
					return
				}
				if failRead.Load() {
					http.Error(writer, "fictional retryable read failure", http.StatusServiceUnavailable)
					return
				}
			case http.MethodPost:
				if failWrite.Load() {
					http.Error(writer, "fictional write rejection", http.StatusForbidden)
					select {
					case writeRejected <- struct{}{}:
					default:
					}
					return
				}
				if holdWrite.Load() {
					signalWrite()
					if !waitForRelease(writer, request, writeRelease) {
						return
					}
				}
			}
		}
		handler.ServeHTTP(writer, request)
	}))
	defer server.Close()
	allocator, stopAllocator := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(chrome), chromedp.UserDataDir(filepath.Join(t.TempDir(), "chrome-profile")),
		chromedp.Flag("headless", true), chromedp.Flag("no-sandbox", true),
	)...)
	browser, stopBrowser := chromedp.NewContext(allocator)
	defer stopBrowser()
	ctx, stopTest := context.WithTimeout(browser, 25*time.Second)
	defer func() {
		releaseOldRead()
		releaseWrite()
		deadline, _ := t.Deadline()
		if err := closeHeadlessBrowser(browser, deadline, chromedp.Cancel, stopTest, stopAllocator); err != nil {
			t.Error(err)
		}
	}()
	run := func(actions ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, actions...); err != nil {
			t.Fatal(err)
		}
	}
	wait := func(event <-chan struct{}, name string) {
		t.Helper()
		select {
		case <-event:
		case <-time.After(4 * time.Second):
			t.Fatalf("waiting for %s", name)
		}
	}
	statusIs := func(message string) chromedp.Action {
		return chromedp.ActionFunc(func(ctx context.Context) error {
			if err := chromedp.PollFunction(`message => document.querySelector("#status").textContent === message`,
				nil, chromedp.WithPollingArgs(message), chromedp.WithPollingTimeout(4*time.Second)).Do(ctx); err != nil {
				var shown string
				statusErr := chromedp.Evaluate(`document.querySelector("#status")?.textContent`, &shown).Do(ctx)
				return errors.Join(fmt.Errorf("wanted status %q, last shown %q after %d awareness GETs: %w",
					message, shown, awarenessReads.Load(), err), statusErr)
			}
			return nil
		})
	}
	selection := func(anchor int) chromedp.Action {
		return chromedp.PollFunction(`anchor => {
			document.querySelector("#editor .cm-content").cmTile.root.view.dispatch({selection: {anchor}});
			return true;
		}`, nil, chromedp.WithPollingArgs(anchor), chromedp.WithPollingTimeout(4*time.Second))
	}
	run(chromedp.Navigate(server.URL+"/?doc="+document.DocumentID),
		chromedp.WaitVisible("#editor .cm-content", chromedp.ByQuery), statusIs("ready"))
	var localReplica string
	run(chromedp.Evaluate(`document.querySelector("#content-cid").textContent.replace(/^local replica: /, "")`, &localReplica))

	// The main editor can become ready before awareness finishes its initial
	// GET. Wait for its first scheduled poll before holding a response.
	wait(pollingStarted, "first scheduled awareness GET")
	// Intent: Bypass Chrome's same-URL cache queue so a real later GET can
	// finish while the earlier response is held. Source: DI-jofol.
	run(chromedp.Evaluate(`(() => {
		const fetch = window.fetch;
		window.fetch = (url, options) => fetch.call(window, url,
			typeof url === "string" && url.endsWith("/awareness") && !options?.method
				? {...options, cache: "no-store"} : options);
	})()`, nil))
	holdOldRead.Store(true)
	wait(oldReadStarted, "older awareness GET")
	failRead.Store(true)
	const readError = "awareness GET failed: 503"
	const writeError = "awareness POST failed: 403"
	run(statusIs(readError))
	run(chromedp.Evaluate(`(() => {
		const status = document.querySelector("#status");
		window.awarenessRecoveryTrace = [status.textContent];
		new MutationObserver(() => window.awarenessRecoveryTrace.push(status.textContent))
			.observe(status, {childList: true});
		const revision = document.querySelector("#revision");
		window.awarenessRecoveryRefreshes = 0;
		new MutationObserver(() => { window.awarenessRecoveryRefreshes++; })
			.observe(revision, {childList: true});
	})()`, nil))
	failWrite.Store(true)
	run(selection(1))
	wait(writeRejected, "rejected awareness POST")
	run(chromedp.Poll(`window.awarenessRecoveryRefreshes > 0`, nil, chromedp.WithPollingTimeout(4*time.Second)), statusIs(readError))
	if err := app.UpdateAwareness(document.DocumentID, "fictional-status-peer", 0, 0, false,
		"Fictional peer", "#d66f1d", "browser", localReplica); err != nil {
		t.Fatal(err)
	}
	releaseOldRead()
	run(chromedp.PollFunction(`peer => document.querySelector("#peer-replica").textContent === "peer observed replica: " + peer`,
		nil, chromedp.WithPollingArgs(localReplica), chromedp.WithPollingTimeout(4*time.Second)), statusIs(readError))
	var trace []string
	run(chromedp.Evaluate("window.awarenessRecoveryTrace", &trace))
	for _, status := range trace {
		if status != readError {
			t.Fatalf("older read, matching awareness, or a timer cleared the newer receive error: %v", trace)
		}
	}
	t.Log("Local selection, a state refresh, and an older successful matching snapshot retained the newer receive error.")

	failRead.Store(false)
	run(statusIs(writeError))
	t.Log("A newer successful awareness GET cleared only the receive error.")
	holdWrite.Store(true)
	failWrite.Store(false)
	run(selection(2))
	wait(writeStarted, "held recovery POST")
	run(statusIs(writeError))
	releaseWrite()
	run(statusIs("ready"))
	t.Log("The send error persisted until the relay accepted the recovery POST.")
}

func TestHeadlessBrowserPublishesDeferredSnapshotAfterCatchUp(t *testing.T) {
	chrome, err := exec.LookPath("google-chrome")
	if err != nil {
		t.Skip("google-chrome not available")
	}
	const documentID = "fictional-deferred-snapshot"
	const initialText = "Fictional initial text"
	const suffixText = "Fictional accepted suffix"
	const concurrentText = "Fictional concurrent edit"
	command := exec.Command("node", "-e", `
const A = require("@automerge/automerge");
const b64 = (bytes) => Buffer.from(bytes).toString("base64");
let doc = A.load(Buffer.from(process.argv[1], "base64"));
let previous = "";
const changes = process.argv.slice(2).map((text) => {
  doc = A.change(doc, (draft) => A.next.splice(draft, ["content"], 0, previous.length, text));
  previous = text;
  return { change: b64(A.getLastLocalChange(doc)), replica: b64(A.save(doc)) };
});
process.stdout.write(JSON.stringify(changes));`, emptyReplicaBase64, initialText, suffixText, concurrentText)
	command.Dir = filepath.Join(repoRoot(t), "web")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("build fictional Automerge changes: %v: %s", err, output)
	}
	var changes []struct{ Change, Replica string }
	if err := json.Unmarshal(output, &changes); err != nil || len(changes) != 3 {
		t.Fatalf("decode fictional changes: count=%d err=%v", len(changes), err)
	}
	for _, scenario := range []struct {
		name       string
		concurrent bool
		wantText   string
	}{{"startup_deferral", false, suffixText}, {"in_flight_conflict", true, concurrentText}} {
		t.Run(scenario.name, func(t *testing.T) {
			app := newLifecycleApp(t, t.TempDir())
			if _, err := app.PostSync(documentID, "fictional-author", "", changes[0].Change, "browser", base64.StdEncoding.EncodeToString([]byte(initialText)), changes[0].Replica); err != nil {
				t.Fatal(err)
			}
			if _, err := app.PostSync(documentID, "fictional-author", "", changes[1].Change, "browser", "", ""); err != nil {
				t.Fatal(err)
			}
			previous := app.State(documentID)
			var attempts atomic.Int32
			var completed sync.Once
			saved := make(chan struct{})
			handler := service.NewServer(app).Handler()
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if request.Method != http.MethodPost || !strings.HasSuffix(request.URL.Path, "/snapshot") {
					handler.ServeHTTP(writer, request)
					return
				}
				// Intent: Accept the concurrent edit after the browser has created its
				// POST and before the write takes the acceptance lock. Source: DI-tonad.
				conflict := attempts.Add(1) == 1 && scenario.concurrent
				if conflict {
					if _, err := app.PostSync(documentID, "fictional-author", "", changes[2].Change, "browser", "", ""); err != nil {
						t.Errorf("append concurrent record: %v", err)
						http.Error(writer, "failed to append fictional change", http.StatusInternalServerError)
						return
					}
				}
				response := httptest.NewRecorder()
				handler.ServeHTTP(response, request)
				if conflict {
					current := app.State(documentID)
					if response.Code != http.StatusConflict || current.SnapshotOffset != previous.SnapshotOffset ||
						current.ReplicaBase64 != previous.ReplicaBase64 || current.TextBase64 != previous.TextBase64 {
						t.Errorf("racing publication did not preserve snapshot: status=%d cursor=%d", response.Code, current.SnapshotOffset)
					}
				}
				for key, values := range response.Header() {
					writer.Header()[key] = values
				}
				writer.WriteHeader(response.Code)
				if _, err := writer.Write(response.Body.Bytes()); err != nil {
					t.Errorf("write snapshot response: %v", err)
				}
				if response.Code == http.StatusOK {
					completed.Do(func() { close(saved) })
				}
			}))
			server.Listener = listenTCP4OrSkip(t)
			server.Start()
			defer server.Close()
			snapshot := runHeadlessBrowserSnapshot(t, chrome, server.URL, documentID, chromedp.ActionFunc(func(ctx context.Context) error {
				select {
				case <-saved:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			}))
			if snapshot.EditorText != scenario.wantText {
				t.Fatalf("displayed %q, want %q", snapshot.EditorText, scenario.wantText)
			}
			feed := app.SyncFeed(documentID, 0, 64)
			current := app.State(documentID)
			expected := base64.StdEncoding.EncodeToString([]byte(scenario.wantText))
			if len(feed.Messages) < 2 || current.SnapshotOffset != feed.NextOffset || current.TextBase64 != expected {
				t.Fatalf("snapshot cursor=%d feed cursor=%d text=%q", current.SnapshotOffset, feed.NextOffset, current.TextBase64)
			}
			if scenario.concurrent && attempts.Load() < 2 {
				t.Fatal("publication did not retry after conflict")
			}
		})
	}
}

func TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart(t *testing.T) {
	chromePath, err := exec.LookPath("google-chrome")
	if err != nil {
		t.Skip("google-chrome not available")
	}

	rootA := filepath.Join(t.TempDir(), "node-a")
	rootB := filepath.Join(t.TempDir(), "node-b")
	identityB, err := transport.LoadOrCreateDTLSIdentity(filepath.Join(rootB, "dtls", "certificate.pem"), filepath.Join(rootB, "dtls", "private-key.pem"))
	if err != nil {
		t.Fatalf("load node b identity: %v", err)
	}
	appA, err := service.NewApp(rootA)
	if err != nil {
		t.Fatalf("new node a: %v", err)
	}
	endpointB := freeUDPAddress(t)
	lossProxy := newPacketLossProxy(t, endpointB, 1)
	defer func() {
		if closeErr := lossProxy.Close(); closeErr != nil {
			t.Errorf("close packet-loss proxy: %v", closeErr)
		}
	}()
	ctxA, cancelA := context.WithCancel(context.Background())
	defer cancelA()
	if _, err := appA.StartDTLSPeerDelivery(ctxA, service.DTLSPeerConfig{ListenEndpoint: "127.0.0.1:0", Peers: []service.DTLSPeerInvite{{Endpoint: lossProxy.Endpoint(), CertificateBase64: base64.StdEncoding.EncodeToString(identityB.DER), CertificateFingerprint: identityB.Fingerprint}}}); err != nil {
		t.Fatalf("start node a dtls: %v", err)
	}

	const documentID = "browser-dtls-recovery"
	const beforeRestart = "browser edit persisted while receiver was unavailable"
	serverAFirst := newBrowserProbeServer(t, appA, browserProbeOptions{editorText: beforeRestart, participantID: "browser-alice", displayName: "Browser Alice", color: "#1d6fd6"})
	runHeadlessBrowser(t, chromePath, serverAFirst.URL, documentID)
	serverAFirst.Close()
	waitForPersistedBrowserText(t, appA, documentID, beforeRestart)

	appB, err := service.NewApp(rootB)
	if err != nil {
		t.Fatalf("new node b: %v", err)
	}
	ctxB, cancelB := context.WithCancel(context.Background())
	defer cancelB()
	nodeB, err := appB.StartDTLSPeerDelivery(ctxB, service.DTLSPeerConfig{ListenEndpoint: endpointB})
	if err != nil {
		t.Fatalf("start node b dtls: %v", err)
	}
	waitForBrowserSyncMessageCount(t, appB, documentID, 1)
	if lossProxy.DroppedPackets() == 0 {
		t.Fatal("packet-loss proxy did not drop a direct-DTLS datagram")
	}
	serverBFirst := newBrowserProbeServer(t, appB, browserProbeOptions{participantID: "browser-bob", displayName: "Browser Bob", color: "#d66f1d"})
	if dom := runHeadlessBrowser(t, chromePath, serverBFirst.URL, documentID); !strings.Contains(dom, beforeRestart) {
		t.Fatalf("browser b did not render retry after receiver became available\n%s", dom)
	}
	serverBFirst.Close()
	cancelB()
	// Intent: Rebind the same endpoint only after the prior listener has
	// released its socket, including active accepted sessions. Source: DI-bulur.
	waitForDTLSPeerShutdown(t, nodeB)

	const duringRestart = "browser edit persisted while receiver restarted"
	serverASecond := newBrowserProbeServer(t, appA, browserProbeOptions{editorText: duringRestart, participantID: "browser-alice", displayName: "Browser Alice", color: "#1d6fd6"})
	runHeadlessBrowser(t, chromePath, serverASecond.URL, documentID)
	serverASecond.Close()
	waitForPersistedBrowserText(t, appA, documentID, duringRestart)

	appB, err = service.NewApp(rootB)
	if err != nil {
		t.Fatalf("restart node b: %v", err)
	}
	ctxB, cancelB = context.WithCancel(context.Background())
	defer cancelB()
	if _, err := appB.StartDTLSPeerDelivery(ctxB, service.DTLSPeerConfig{ListenEndpoint: endpointB}); err != nil {
		t.Fatalf("restart node b dtls: %v", err)
	}
	waitForBrowserSyncMessageCount(t, appB, documentID, 2)
	serverBFinal := newBrowserProbeServer(t, appB, browserProbeOptions{participantID: "browser-bob", displayName: "Browser Bob", color: "#d66f1d"})
	defer serverBFinal.Close()
	if dom := runHeadlessBrowser(t, chromePath, serverBFinal.URL, documentID); !strings.Contains(dom, duringRestart) {
		t.Fatalf("browser b did not render retry after receiver restart\n%s", dom)
	}
}

func runHeadlessBrowser(t *testing.T, chromePath, serverURL, documentID string) string {
	t.Helper()
	return runHeadlessBrowserSnapshot(t, chromePath, serverURL, documentID).HTML
}

type browserSnapshot struct {
	HTML           string
	EditorText     string
	DisplayName    string
	Color          string
	PeerBadgesHTML string
}

const (
	headlessBrowserGracefulCloseTimeout = 2 * time.Second
	headlessBrowserAllocatorWaitTimeout = 3 * time.Second
)

func runHeadlessBrowserSnapshot(t *testing.T, chromePath, serverURL, documentID string, observations ...chromedp.Action) browserSnapshot {
	t.Helper()
	// Intent: Drive Chrome through DevTools rather than virtual time, because a
	// WebRTC DataChannel needs real ICE/DTLS timers before the document editor
	// can declare its direct-DTLS browser transport ready. Source: DI-rubaj.
	allocatorContext, cancelAllocator := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(chromePath),
		chromedp.UserDataDir(filepath.Join(t.TempDir(), "chrome-profile")),
		chromedp.Flag("headless", true),
		chromedp.Flag("no-sandbox", true),
		chromedp.Flag("disable-gpu", true),
	)...)
	browserContext, _ := chromedp.NewContext(allocatorContext)
	testContext, cancelTest := context.WithTimeout(browserContext, 20*time.Second)

	var snapshot browserSnapshot
	runErr := chromedp.Run(testContext,
		chromedp.Navigate(serverURL+"/?doc="+documentID),
		chromedp.WaitVisible("#editor .cm-content", chromedp.ByQuery),
		chromedp.Poll(`(() => {
			const transport = document.querySelector("#transport-mode")?.textContent || "";
			const status = document.querySelector("#status");
			return transport.includes("browser sync: webrtc") &&
				transport.includes("awareness: webrtc") &&
				status?.classList.contains("status-ready");
		})()`, nil, chromedp.WithPollingInterval(50*time.Millisecond)),
		// Let the editor's probe submit its CodeMirror change through the
		// established DataChannel before this browser context is released.
		chromedp.Sleep(500*time.Millisecond),
		chromedp.Tasks(observations),
		chromedp.OuterHTML("html", &snapshot.HTML, chromedp.ByQuery),
		chromedp.Evaluate(`(() => {
			const editor = document.querySelector("#editor .cm-content");
			const lines = editor ? [...editor.querySelectorAll(".cm-line")].map((line) => {
				const copy = line.cloneNode(true);
				copy.querySelectorAll(".grid-remote-cursor").forEach((node) => node.remove());
				return copy.textContent || "";
			}) : [];
			return {
				editorText: lines.join("\n"),
				displayName: document.querySelector("#display-name")?.value || "",
				color: document.querySelector("#color")?.value || "",
				peerBadgesHTML: document.querySelector("#peer-badges")?.innerHTML || "",
			};
		})()`, &snapshot),
	)
	deadline, _ := t.Deadline()
	closeErr := closeHeadlessBrowser(browserContext, deadline, chromedp.Cancel, cancelTest, cancelAllocator)
	if runErr != nil {
		runErr = fmt.Errorf("chrome direct-DTLS browser session: %w", runErr)
	}
	if closeErr != nil {
		closeErr = fmt.Errorf("close Chrome direct-DTLS browser session: %w", closeErr)
	}
	if err := errors.Join(runErr, closeErr); err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func closeHeadlessBrowser(browserContext context.Context, fixtureDeadline time.Time, gracefulClose func(context.Context) error, cancelTest, cancelAllocator context.CancelFunc) error {
	// Intent: Wait for the owned Chrome process before testing.T removes its
	// profile. Bound the DevTools close and allocator join separately, with
	// time to report failure before the package timeout. Source: DI-zogub.
	now := time.Now()
	cleanupDeadline := now.Add(headlessBrowserGracefulCloseTimeout + headlessBrowserAllocatorWaitTimeout)
	if !fixtureDeadline.IsZero() && fixtureDeadline.Add(-100*time.Millisecond).Before(cleanupDeadline) {
		cleanupDeadline = fixtureDeadline.Add(-100 * time.Millisecond)
	}
	gracefulDeadline := cleanupDeadline.Add(-headlessBrowserAllocatorWaitTimeout)
	var gracefulErr error
	if now.Before(gracefulDeadline) {
		closeContext, cancelClose := context.WithDeadline(browserContext, gracefulDeadline)
		closed := make(chan error, 1)
		go func() { closed <- gracefulClose(closeContext) }()
		// Intent: chromedp can cancel the parent as part of a successful
		// Browser.close. Wait for its return independently so that cancellation
		// cannot replace a successful result. Source: DI-fozut.
		supervisor := time.NewTimer(time.Until(gracefulDeadline))
		select {
		case gracefulErr = <-closed:
		case <-supervisor.C:
			select {
			case gracefulErr = <-closed:
			default:
				gracefulErr = context.DeadlineExceeded
			}
		}
		supervisor.Stop()
		cancelClose()
	} else {
		gracefulErr = fmt.Errorf("graceful close skipped to leave time for allocator cleanup: %w", context.DeadlineExceeded)
	}
	if gracefulErr != nil {
		gracefulErr = fmt.Errorf("graceful Chrome close: %w", gracefulErr)
	}

	// Intent: Always cancel only this fixture's process contexts. The allocator
	// joins the owned Chrome process, including when Browser.close never replies.
	// A successful join does not erase a graceful-close failure. Source: DI-zogub.
	cancelTest()
	allocatorDone := make(chan struct{})
	go func() {
		cancelAllocator()
		close(allocatorDone)
	}()
	allocatorDeadline := time.Now().Add(headlessBrowserAllocatorWaitTimeout)
	if cleanupDeadline.Before(allocatorDeadline) {
		allocatorDeadline = cleanupDeadline
	}
	wait := time.NewTimer(time.Until(allocatorDeadline))
	defer wait.Stop()
	select {
	case <-allocatorDone:
		if gracefulErr != nil {
			return fmt.Errorf("%w (owned allocator joined)", gracefulErr)
		}
		return gracefulErr
	case <-wait.C:
		return errors.Join(gracefulErr, fmt.Errorf("owned allocator wait expired; Chrome exit unconfirmed: %w", context.DeadlineExceeded))
	}
}

func TestCloseHeadlessBrowser(t *testing.T) {
	t.Run("graceful", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		joined := make(chan struct{})
		err := closeHeadlessBrowser(context.Background(), time.Time{}, func(closeContext context.Context) error {
			if _, ok := closeContext.Deadline(); !ok {
				return errors.New("graceful close has no deadline")
			}
			return nil
		}, cancel, func() { close(joined) })
		if err != nil || ctx.Err() == nil {
			t.Fatalf("graceful cleanup: error=%v action context=%v", err, ctx.Err())
		}
		select {
		case <-joined:
		default:
			t.Fatal("graceful cleanup returned before allocator joined")
		}
	})
	t.Run("successful_close_cancels_parent", func(t *testing.T) {
		browserContext, cancelBrowser := context.WithCancel(context.Background())
		defer cancelBrowser()
		joined := make(chan struct{})
		err := closeHeadlessBrowser(browserContext, time.Time{}, func(closeContext context.Context) error {
			// Intent: Reproduce the cancellation that chromedp performs before
			// returning success. The allocator must not start early. Source: DI-fozut.
			cancelBrowser()
			<-closeContext.Done()
			select {
			case <-joined:
				return errors.New("allocator joined before graceful close returned")
			case <-time.After(100 * time.Millisecond):
				return nil
			}
		}, func() {}, func() { close(joined) })
		if err != nil || !errors.Is(browserContext.Err(), context.Canceled) {
			t.Fatalf("successful close misclassified as failure: close=%v parent=%v", err, browserContext.Err())
		}
	})
	t.Run("unanswered_close_then_allocator_join", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		joined := make(chan struct{})
		err := closeHeadlessBrowser(context.Background(), time.Now().Add(headlessBrowserAllocatorWaitTimeout+time.Second), func(context.Context) error {
			close(started)
			<-release
			return nil
		}, func() {}, func() {
			close(release)
			close(joined)
		})
		if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "owned allocator joined") {
			t.Fatalf("want visible graceful timeout with completed allocator cleanup, got %v", err)
		}
		select {
		case <-started:
		default:
			t.Fatal("fixture did not exercise the unanswered graceful close")
		}
		select {
		case <-joined:
		default:
			t.Fatal("allocator cleanup was not confirmed")
		}
	})
	t.Run("fallback_wait_expires", func(t *testing.T) {
		closeFailure := errors.New("fictional Browser.close error")
		release := make(chan struct{})
		joined := make(chan struct{})
		defer func() {
			close(release)
			select {
			case <-joined:
			case <-time.After(time.Second):
				t.Error("test allocator did not finish after release")
			}
		}()
		err := closeHeadlessBrowser(context.Background(), time.Time{}, func(context.Context) error {
			return closeFailure
		}, func() {}, func() {
			<-release
			close(joined)
		})
		if !errors.Is(err, closeFailure) || !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "exit unconfirmed") {
			t.Fatalf("want both close error and unconfirmed allocator timeout, got %v", err)
		}
	})
}

func assertBrowserSnapshot(t *testing.T, snapshot browserSnapshot, wantText, wantName, wantColor string) {
	t.Helper()
	if snapshot.EditorText != wantText {
		t.Fatalf("rendered editor text = %q, want %q\n%s", snapshot.EditorText, wantText, snapshot.HTML)
	}
	if snapshot.DisplayName != wantName || strings.ToLower(snapshot.Color) != wantColor {
		t.Fatalf("rendered local identity = (%q, %q), want (%q, %q)\n%s", snapshot.DisplayName, snapshot.Color, wantName, wantColor, snapshot.HTML)
	}
}

func waitForPersistedBrowserText(t *testing.T, app *service.App, documentID, want string) {
	t.Helper()
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		state := app.State(documentID)
		text, err := base64.StdEncoding.DecodeString(state.TextBase64)
		if err != nil {
			t.Fatalf("decode %s document state: %v", documentID, err)
		}
		if string(text) == want {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	state := app.State(documentID)
	text, err := base64.StdEncoding.DecodeString(state.TextBase64)
	if err != nil {
		t.Fatalf("decode final %s document state: %v", documentID, err)
	}
	t.Fatalf("persisted document = %q, want %q", string(text), want)
}

func waitForBrowserSyncMessageCount(t *testing.T, app *service.App, documentID string, want int) {
	t.Helper()
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		if len(app.SyncFeed(documentID, 0, 64).Messages) >= want {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	got := len(app.SyncFeed(documentID, 0, 64).Messages)
	t.Fatalf("direct-DTLS sync messages = %d, want at least %d", got, want)
}

type packetLossProxy struct {
	listener  *net.UDPConn
	upstream  *net.UDPAddr
	dropFirst int

	mu       sync.Mutex
	dropped  int
	flows    map[string]*packetLossProxyFlow
	closing  bool
	workers  sync.WaitGroup
	proxyErr error
}

type packetLossProxyFlow struct {
	client   *net.UDPAddr
	upstream *net.UDPConn
}

func newPacketLossProxy(t *testing.T, upstream string, dropFirst int) *packetLossProxy {
	t.Helper()
	upstreamAddress, err := net.ResolveUDPAddr("udp", upstream)
	if err != nil {
		t.Fatalf("resolve packet-loss upstream: %v", err)
	}
	listener, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("listen packet-loss proxy: %v", err)
	}
	proxy := &packetLossProxy{
		listener:  listener,
		upstream:  upstreamAddress,
		dropFirst: dropFirst,
		flows:     make(map[string]*packetLossProxyFlow),
	}
	proxy.workers.Add(1)
	go proxy.forward()
	return proxy
}

func (proxy *packetLossProxy) Endpoint() string {
	return proxy.listener.LocalAddr().String()
}

func (proxy *packetLossProxy) DroppedPackets() int {
	proxy.mu.Lock()
	defer proxy.mu.Unlock()
	return proxy.dropped
}

func (proxy *packetLossProxy) Close() error {
	// Intent: Stop admitting flows before closing the sockets that wake the
	// forwarding workers. Surface unexpected listener failures after joining
	// all workers. Source: DI-parul.
	proxy.mu.Lock()
	proxy.closing = true
	flows := proxy.flows
	proxy.flows = nil
	proxy.mu.Unlock()

	listenerErr := proxy.listener.Close()
	if listenerErr != nil {
		listenerErr = fmt.Errorf("close packet-loss proxy listener: %w", listenerErr)
	}
	for _, flow := range flows {
		if err := flow.upstream.Close(); err != nil {
			proxy.recordProxyError(fmt.Errorf("close packet-loss proxy flow for %s: %w", flow.client, err))
		}
	}
	proxy.workers.Wait()
	proxy.mu.Lock()
	defer proxy.mu.Unlock()
	return errors.Join(listenerErr, proxy.proxyErr)
}

func (proxy *packetLossProxy) forward() {
	defer proxy.workers.Done()
	buffer := make([]byte, 64*1024)
	for {
		count, client, err := proxy.listener.ReadFromUDP(buffer)
		if err != nil {
			proxy.recordProxyError(fmt.Errorf("read packet-loss proxy listener: %w", err))
			return
		}
		packet := append([]byte(nil), buffer[:count]...)
		proxy.mu.Lock()
		if proxy.closing {
			proxy.mu.Unlock()
			return
		}
		if proxy.dropped < proxy.dropFirst {
			proxy.dropped++
			proxy.mu.Unlock()
			continue
		}
		flow, flowErr := proxy.flowLocked(client)
		proxy.mu.Unlock()
		if flowErr != nil {
			log.Printf("packet-loss proxy dial upstream for %s: %v", client, flowErr)
			continue
		}
		if _, writeErr := flow.upstream.Write(packet); writeErr != nil {
			if !errors.Is(writeErr, net.ErrClosed) {
				log.Printf("packet-loss proxy write upstream for %s: %v", client, writeErr)
			}
			proxy.retireFlow(flow)
		}
	}
}

func (proxy *packetLossProxy) flowLocked(client *net.UDPAddr) (*packetLossProxyFlow, error) {
	key := client.String()
	if flow := proxy.flows[key]; flow != nil {
		return flow, nil
	}
	upstream, err := net.DialUDP("udp", nil, proxy.upstream)
	if err != nil {
		return nil, err
	}
	flow := &packetLossProxyFlow{client: client, upstream: upstream}
	proxy.flows[key] = flow
	proxy.workers.Add(1)
	go proxy.returnPackets(flow)
	return flow, nil
}

func (proxy *packetLossProxy) returnPackets(flow *packetLossProxyFlow) {
	defer proxy.workers.Done()
	defer proxy.retireFlow(flow)
	buffer := make([]byte, 64*1024)
	for {
		count, err := flow.upstream.Read(buffer)
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				log.Printf("packet-loss proxy read upstream for %s: %v", flow.client, err)
			}
			return
		}
		if _, writeErr := proxy.listener.WriteToUDP(buffer[:count], flow.client); writeErr != nil {
			proxy.recordProxyError(fmt.Errorf("write packet-loss proxy listener to %s: %w", flow.client, writeErr))
			return
		}
	}
}

func (proxy *packetLossProxy) retireFlow(flow *packetLossProxyFlow) {
	// Intent: Isolate a failed UDP flow and let later packets recreate it.
	// Only the current map owner removes the entry and closes its socket,
	// so a late return worker cannot remove its replacement. Source: DI-parul.
	key := flow.client.String()
	proxy.mu.Lock()
	if proxy.flows[key] != flow {
		proxy.mu.Unlock()
		return
	}
	delete(proxy.flows, key)
	proxy.mu.Unlock()
	if err := flow.upstream.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		proxy.recordProxyError(fmt.Errorf("retire packet-loss proxy flow for %s: %w", flow.client, err))
	}
}

func (proxy *packetLossProxy) recordProxyError(err error) {
	proxy.mu.Lock()
	defer proxy.mu.Unlock()
	if proxy.closing && errors.Is(err, net.ErrClosed) {
		return
	}
	proxy.proxyErr = errors.Join(proxy.proxyErr, err)
}

// Intent: A failed write on an existing flow must leave the listener able
// to forward the same client's next packet on a new flow. Source: DI-parul.
func TestPacketLossProxyContinuesAfterUpstreamWriteFailure(t *testing.T) {
	listen := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}
	receiver, err := net.ListenUDP("udp4", listen)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := receiver.Close(); err != nil {
			t.Error(err)
		}
	})
	proxy := newPacketLossProxy(t, receiver.LocalAddr().String(), 0)
	t.Cleanup(func() {
		// The original helper returns early if the seeded socket is already
		// closed. Release its listener even when running that control.
		if err := proxy.Close(); err != nil {
			if !errors.Is(err, net.ErrClosed) {
				t.Error(err)
			}
			if closeErr := proxy.listener.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
				t.Error(closeErr)
			}
		}
	})
	destination, err := net.ResolveUDPAddr("udp4", proxy.Endpoint())
	if err != nil {
		t.Fatal(err)
	}
	client, err := net.DialUDP("udp4", nil, destination)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	upstream, err := net.DialUDP("udp4", nil, receiver.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	if err := upstream.Close(); err != nil {
		t.Fatal(err)
	}
	address := client.LocalAddr().(*net.UDPAddr)
	proxy.mu.Lock()
	proxy.flows[address.String()] = &packetLossProxyFlow{client: address, upstream: upstream}
	proxy.mu.Unlock()
	if err := receiver.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	for _, packet := range []string{"retire closed flow", "forward on replacement"} {
		if _, err := client.Write([]byte(packet)); err != nil {
			t.Fatal(err)
		}
	}
	var packet [64]byte
	count, _, err := receiver.ReadFromUDP(packet[:])
	if err != nil || string(packet[:count]) != "forward on replacement" {
		t.Fatalf("forward after upstream write failure: packet=%q err=%v", packet[:count], err)
	}
}

func TestPacketLossProxyPreservesReplacement(t *testing.T) {
	receiver, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := receiver.Close(); err != nil {
			t.Error(err)
		}
	})
	proxy := newPacketLossProxy(t, receiver.LocalAddr().String(), 0)
	t.Cleanup(func() {
		if err := proxy.Close(); err != nil {
			t.Error(err)
		}
	})
	client := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 12345}
	proxy.mu.Lock()
	original, err := proxy.flowLocked(client)
	proxy.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	proxy.retireFlow(original)
	proxy.mu.Lock()
	replacement, err := proxy.flowLocked(client)
	proxy.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	// A late cleanup for the previous worker cannot unmap the new socket.
	proxy.retireFlow(original)
	proxy.mu.Lock()
	current := proxy.flows[client.String()]
	proxy.mu.Unlock()
	if current != replacement || replacement == original {
		t.Fatal("stale cleanup removed or reused the original flow")
	}
	if err := replacement.upstream.SetReadDeadline(time.Time{}); err != nil {
		t.Fatalf("replacement socket was closed: %v", err)
	}
}

func TestPacketLossProxyReportsSharedListenerFailure(t *testing.T) {
	proxy := newPacketLossProxy(t, "127.0.0.1:0", 0)
	if err := proxy.listener.Close(); err != nil {
		t.Fatal(err)
	}
	// No clients or return workers are active. Let the shared read observe
	// the unexpected closure before beginning the normal proxy shutdown.
	proxy.workers.Wait()
	err := proxy.Close()
	if !errors.Is(err, net.ErrClosed) || !strings.Contains(err.Error(), "read packet-loss proxy listener") {
		t.Fatalf("unexpected shared listener failure was lost: %v", err)
	}
}

// Intent: A refusal while B is offline must leave the proxy able to carry
// the same signed envelope to B after rebind. Source: DI-parul.
func TestPacketLossProxyDeliversAfterReceiverRestart(t *testing.T) {
	const documentID = "fictional-packet-loss-proxy-restart"
	sender := newLifecycleApp(t, filepath.Join(t.TempDir(), "node-a"))
	rootB := filepath.Join(t.TempDir(), "node-b")
	receiver := newLifecycleApp(t, rootB)
	client, _, _, err := transport.NewDTLSIdentity()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	node, err := receiver.StartDTLSPeerDelivery(ctx, service.DTLSPeerConfig{ListenEndpoint: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	proxy := newPacketLossProxy(t, node.Endpoint, 1)
	defer func() {
		if err := proxy.Close(); err != nil {
			t.Error(err)
		}
	}()
	makeEnvelope := func(text string) (crdt.SyncRecord, string) {
		t.Helper()
		record, err := sender.PostSync(documentID, "alice", "", base64.StdEncoding.EncodeToString([]byte(text)), "browser", "", "")
		if err != nil {
			t.Fatal(err)
		}
		entries, _ := sender.PeerEntriesSince(record.Offset, 1)
		if len(entries) != 1 || entries[0].EnvelopeCID != record.EnvelopeCID {
			t.Fatalf("no exact outbound envelope for %s", record.EnvelopeCID)
		}
		return record, entries[0].RawBase64
	}

	first, firstRaw := makeEnvelope("fictional first edit")
	receipt, err := transport.DTLSSend(proxy.Endpoint(), client, node.Identity.DER, node.Identity.Fingerprint, []byte(firstRaw))
	before := receiver.SyncFeed(documentID, 0, 8).Messages
	if err != nil || string(receipt) != "accepted" || len(before) != 1 || before[0].EnvelopeCID != first.EnvelopeCID {
		t.Fatalf("initial proxy send: receipt=%q err=%v accepted=%d", receipt, err, len(before))
	}
	if proxy.DroppedPackets() != 1 {
		t.Fatalf("dropped datagrams = %d, want 1", proxy.DroppedPackets())
	}
	cancel()
	waitForDTLSPeerShutdown(t, node)

	second, secondRaw := makeEnvelope("fictional second edit")
	receipt, err = transport.DTLSSend(proxy.Endpoint(), client, node.Identity.DER, node.Identity.Fingerprint, []byte(secondRaw))
	if len(receipt) != 0 || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("send during receiver downtime: receipt=%q err=%v, want handshake deadline", receipt, err)
	}

	reopened := newLifecycleApp(t, rootB)
	restart, stop := context.WithCancel(context.Background())
	defer stop()
	replacement, err := reopened.StartDTLSPeerDelivery(restart, service.DTLSPeerConfig{ListenEndpoint: node.Endpoint})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		stop()
		waitForDTLSPeerShutdown(t, replacement)
	}()
	if replacement.Endpoint != node.Endpoint || replacement.Identity.Fingerprint != node.Identity.Fingerprint ||
		!bytes.Equal(replacement.Identity.DER, node.Identity.DER) {
		t.Fatal("receiver endpoint or persisted identity changed on rebind")
	}
	before = reopened.SyncFeed(documentID, 0, 8).Messages
	if len(before) != 1 || before[0].EnvelopeCID != first.EnvelopeCID {
		t.Fatalf("unexpected receiver feed before fresh send: %+v", before)
	}
	receipt, err = transport.DTLSSend(proxy.Endpoint(), client, node.Identity.DER, node.Identity.Fingerprint, []byte(secondRaw))
	if err != nil || string(receipt) != "accepted" {
		t.Fatalf("post-rebind send: receipt=%q err=%v", receipt, err)
	}
	after := reopened.SyncFeed(documentID, 0, 8).Messages
	if len(after) != 2 || after[0].EnvelopeCID != first.EnvelopeCID ||
		after[1].EnvelopeCID != second.EnvelopeCID || after[1].MessageBase64 != second.MessageBase64 {
		t.Fatalf("post-rebind accepted feed does not contain the two exact changes in order: %+v", after)
	}
	entries, _ := reopened.PeerEntriesSince(0, 8)
	if len(entries) != 2 || entries[0].EnvelopeCID != first.EnvelopeCID ||
		entries[1].EnvelopeCID != second.EnvelopeCID || entries[1].RawBase64 != secondRaw {
		t.Fatalf("post-rebind raw log does not contain exactly one copy of each envelope: %+v", entries)
	}
	t.Logf("accepted one exact copy of %s after same-endpoint and same-identity rebind", second.EnvelopeCID)
}

func TestHeadlessBrowserLateJoinRendersSharedText(t *testing.T) {
	chromePath, err := exec.LookPath("google-chrome")
	if err != nil {
		t.Skip("google-chrome not available")
	}

	app, err := service.NewApp(filepath.Join(t.TempDir(), "relay"))
	if err != nil {
		t.Fatalf("new app: %v", err)
	}
	server := newBrowserProbeServer(t, app)
	defer server.Close()

	repo := repoRoot(t)
	browserA := startJSONProcess(t, repo, "node", filepath.Join(repo, "service", "testdata", "browser-harness.mjs"))
	defer browserA.Close()
	browserA.WaitForType(t, "ready")
	browserA.Send(t, map[string]any{
		"type":           "connect",
		"relay_url":      server.URL,
		"participant_id": "browser-a",
		"doc_id":         "demo",
		"display_name":   "Browser A",
		"color":          "#1d6fd6",
	})
	browserA.WaitForType(t, "opened")

	const shared = "# Incognito Probe\n\nShared text should appear here."
	browserA.Send(t, map[string]any{
		"type":    "set_text",
		"content": shared,
	})
	browserA.WaitForMessage(t, func(message map[string]any) bool {
		return stringField(t, message, "type") == "local_change" && stringField(t, message, "content") == shared
	})

	dom := runHeadlessBrowser(t, chromePath, server.URL, "demo")
	required := []string{
		"browser sync: webrtc",
		`"webrtc_offer_posted":true`,
		"# Incognito Probe",
		"Shared text should appear here.",
		`id="startup-probe"`,
	}
	for _, marker := range required {
		if !strings.Contains(dom, marker) {
			t.Fatalf("rendered dom missing %q\n%s", marker, dom)
		}
	}
}

func TestHeadlessBrowserRecoversFromBlankSnapshotState(t *testing.T) {
	chromePath, err := exec.LookPath("google-chrome")
	if err != nil {
		t.Skip("google-chrome not available")
	}

	app, err := service.NewApp(filepath.Join(t.TempDir(), "relay"))
	if err != nil {
		t.Fatalf("new app: %v", err)
	}
	server := newBrowserProbeServer(t, app, browserProbeOptions{poisonBlankSnapshotState: true})
	defer server.Close()

	repo := repoRoot(t)
	browserA := startJSONProcess(t, repo, "node", filepath.Join(repo, "service", "testdata", "browser-harness.mjs"))
	defer browserA.Close()
	browserA.WaitForType(t, "ready")
	browserA.Send(t, map[string]any{
		"type":           "connect",
		"relay_url":      server.URL,
		"participant_id": "browser-a",
		"doc_id":         "demo",
		"display_name":   "Browser A",
		"color":          "#1d6fd6",
	})
	browserA.WaitForType(t, "opened")

	const shared = "# Incognito Probe\n\nShared text should appear here."
	browserA.Send(t, map[string]any{
		"type":    "set_text",
		"content": shared,
	})
	browserA.WaitForMessage(t, func(message map[string]any) bool {
		return stringField(t, message, "type") == "local_change" && stringField(t, message, "content") == shared
	})

	dom := runHeadlessBrowser(t, chromePath, server.URL, "demo")
	required := []string{
		"browser sync: webrtc",
		`"webrtc_offer_posted":true`,
		"# Incognito Probe",
		"Shared text should appear here.",
		`id="startup-probe"`,
	}
	for _, marker := range required {
		if !strings.Contains(dom, marker) {
			t.Fatalf("rendered dom missing %q\n%s", marker, dom)
		}
	}
}

type browserProbeOptions struct {
	poisonBlankSnapshotState bool
	editorText               string
	participantID            string
	displayName              string
	color                    string
}

func newBrowserProbeServer(t *testing.T, app *service.App, options ...browserProbeOptions) *httptest.Server {
	t.Helper()

	indexPath := filepath.Join(repoRoot(t), "web", "index.html")
	indexHTML, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatalf("read index html: %v", err)
	}
	probeOptions := browserProbeOptions{
		participantID: "browser-test",
		displayName:   "Browser Test",
		color:         "#1d6fd6",
	}
	if len(options) > 0 {
		provided := options[0]
		probeOptions.poisonBlankSnapshotState = provided.poisonBlankSnapshotState
		probeOptions.editorText = provided.editorText
		if provided.participantID != "" {
			probeOptions.participantID = provided.participantID
		}
		if provided.displayName != "" {
			probeOptions.displayName = provided.displayName
		}
		if provided.color != "" {
			probeOptions.color = provided.color
		}
	}
	editorText, err := json.Marshal(probeOptions.editorText)
	if err != nil {
		t.Fatalf("marshal browser edit text: %v", err)
	}
	participantID, err := json.Marshal(probeOptions.participantID)
	if err != nil {
		t.Fatalf("marshal browser participant id: %v", err)
	}
	preferences, err := json.Marshal(map[string]string{
		"displayName": probeOptions.displayName,
		"color":       probeOptions.color,
	})
	if err != nil {
		t.Fatalf("marshal browser preferences: %v", err)
	}
	probeHTML := bytes.Replace(indexHTML, []byte("</body>"), []byte(`<div id="startup-probe" hidden></div>
<script>
// Intent: Observe local browser carriage events separately from the rendered
// transport label so this headless proof does not treat UI timing as protocol
// evidence. Source: DI-gofut; DI-raron
const transportEvidence = { webrtc_offer_posted: false, recovery_sync_reads: 0 };
// Intent: Give cross-node browser acceptance runs stable, human-readable
// presence identities so cursor and color evidence identifies its source.
// Source: DI-pirov.
window.sessionStorage.setItem("grid-editor-participant-id", `+string(participantID)+`);
window.localStorage.setItem("grid-editor-phase1-preferences", JSON.stringify(`+string(preferences)+`));
const browserEditorProofText = `+string(editorText)+`;
let browserEditorProofApplied = false;
const nativeFetch = window.fetch.bind(window);
window.fetch = async (input, init) => {
  const requestURL = new URL(input instanceof Request ? input.url : String(input), window.location.href);
  const method = init?.method || (input instanceof Request ? input.method : "GET");
  if (method === "GET" && requestURL.pathname.endsWith("/sync")) {
    transportEvidence.recovery_sync_reads += 1;
  }
  if (method === "POST" && requestURL.pathname.endsWith("/webrtc-offer")) {
    transportEvidence.webrtc_offer_posted = true;
  }
  return nativeFetch(input, init);
};
const startupProbeTimer = setInterval(() => {
  const content = document.querySelector(".cm-content");
  const target = document.getElementById("startup-probe");
  if (!content || !target) {
    return;
  }
  const text = content.textContent || "";
  if (browserEditorProofText && !browserEditorProofApplied && document.getElementById("status")?.classList.contains("status-ready")) {
    // Intent: Exercise the actual CodeMirror browser surface so this test
    // proves an editor-originated change reaches the persistent document path.
    // Source: DI-zegov; DI-gafit
    content.focus();
    document.execCommand("selectAll", false, null);
    document.execCommand("insertText", false, browserEditorProofText);
    browserEditorProofApplied = true;
  }
  target.textContent = JSON.stringify({ text, transport_evidence: transportEvidence });
  if (text.includes("Shared text should appear here.") && transportEvidence.webrtc_offer_posted) {
    clearInterval(startupProbeTimer);
  }
}, 50);
</script></body>`), 1)

	handler := service.NewServer(app).Handler()
	server := &httptest.Server{
		Listener: listenTCP4OrSkip(t),
		Config: &http.Server{
			Handler: http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if request.URL.Path == "/" {
					writer.Header().Set("Content-Type", "text/html; charset=utf-8")
					_, _ = writer.Write(probeHTML)
					return
				}
				if probeOptions.poisonBlankSnapshotState && request.URL.Path == "/api/local/documents/demo/state" {
					state := app.State("demo")
					state.ReplicaBase64 = emptyReplicaBase64
					state.TextBase64 = ""
					state.SnapshotPresent = true
					state.SnapshotOffset = state.NextOffset + 99
					writer.Header().Set("Content-Type", "application/json")
					if err := json.NewEncoder(writer).Encode(state); err != nil {
						t.Fatalf("encode poisoned state: %v", err)
					}
					return
				}
				handler.ServeHTTP(writer, request)
			}),
		},
	}
	server.Start()
	return server
}
