// Command grid-dtls-bridge drives one visible Grid Editor browser session for
// the direct-DTLS two-host acceptance proof. It is intentionally a test
// embodiment tool, not a browser transport implementation.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

type browserProofConfig struct {
	URL                  string
	DocumentID           string
	ParticipantID        string
	DisplayName          string
	Color                string
	SetText              string
	ExpectText           string
	ExpectPeerName       string
	ExpectPeerColor      string
	ExpectLocalReplicaID string
	ExpectPeerReplicaID  string
	RequirePeerCursor    bool
	RequireConverged     bool
	ArtifactDirectory    string
	ReadyFile            string
	OzonePlatform        string
	Timeout              time.Duration
}

type browserProofSnapshot struct {
	DocumentID          string              `json:"document_id"`
	EditorText          string              `json:"editor_text"`
	EditorTextSHA256    string              `json:"editor_text_sha256"`
	DisplayName         string              `json:"display_name"`
	Color               string              `json:"color"`
	PeerBadgesHTML      string              `json:"peer_badges_html"`
	RemoteCursorCount   int                 `json:"remote_cursor_count"`
	LocalReplicaCID     string              `json:"local_replica_cid"`
	PeerReplicaCID      string              `json:"peer_replica_cid"`
	ConvergenceText     string              `json:"convergence_text"`
	ConvergenceClass    string              `json:"convergence_class"`
	StatusText          string              `json:"status_text"`
	StatusClass         string              `json:"status_class"`
	TransportText       string              `json:"transport_text"`
	RevisionText        string              `json:"revision_text"`
	PageErrors          []string            `json:"page_errors"`
	DataChannels        map[string]string   `json:"data_channels"`
	DataChannelMessages map[string][]string `json:"data_channel_messages"`
	IntervalTicks       map[string]int      `json:"interval_ticks"`
	ReplicaSHA256       string              `json:"replica_sha256"`
	Screenshot          string              `json:"screenshot"`
}

type relayState struct {
	ReplicaBase64 string `json:"replica_base64"`
}

func main() {
	config := browserProofConfig{}
	var timeoutSeconds int
	flag.StringVar(&config.URL, "url", "", "local Grid Editor node URL")
	flag.StringVar(&config.DocumentID, "doc", "", "document ID")
	flag.StringVar(&config.ParticipantID, "participant", "", "stable browser participant ID")
	flag.StringVar(&config.DisplayName, "display-name", "", "visible browser display name")
	flag.StringVar(&config.Color, "color", "", "visible browser color")
	flag.StringVar(&config.SetText, "set-text", "", "replace the visible CodeMirror document text")
	flag.StringVar(&config.ExpectText, "expect-text", "", "require exact rendered CodeMirror text")
	flag.StringVar(&config.ExpectPeerName, "expect-peer-name", "", "require this visible remote peer name")
	flag.StringVar(&config.ExpectPeerColor, "expect-peer-color", "", "require this visible remote peer color")
	flag.StringVar(&config.ExpectLocalReplicaID, "expect-local-replica-id", "", "require this visible local replica identifier")
	flag.StringVar(&config.ExpectPeerReplicaID, "expect-peer-replica-id", "", "require this visible peer-observed replica identifier")
	flag.BoolVar(&config.RequirePeerCursor, "require-peer-cursor", false, "require a rendered remote cursor")
	flag.BoolVar(&config.RequireConverged, "require-converged", false, "require visible peer-observed replica convergence")
	flag.StringVar(&config.ArtifactDirectory, "artifacts", "", "directory for a proof PNG and JSON output")
	flag.StringVar(&config.ReadyFile, "ready-file", "", "write this marker after the visible CodeMirror UI loads")
	flag.StringVar(&config.OzonePlatform, "ozone-platform", "", "headed Chrome display platform: wayland or x11")
	flag.IntVar(&timeoutSeconds, "timeout-seconds", 120, "browser proof deadline")
	flag.Parse()
	config.Timeout = time.Duration(timeoutSeconds) * time.Second

	if err := config.validate(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(64)
	}
	if err := runBrowserProof(config); err != nil {
		fmt.Fprintln(os.Stderr, "grid-dtls-bridge:", err)
		os.Exit(1)
	}
}

func (config browserProofConfig) validate() error {
	if config.URL == "" || config.DocumentID == "" || config.ParticipantID == "" || config.DisplayName == "" || config.Color == "" {
		return fmt.Errorf("-url, -doc, -participant, -display-name, and -color are required")
	}
	if config.ArtifactDirectory == "" {
		return fmt.Errorf("-artifacts is required so visible proof evidence is retained")
	}
	if config.Timeout <= 0 {
		return fmt.Errorf("-timeout-seconds must be positive")
	}
	if (config.ExpectLocalReplicaID == "") != (config.ExpectPeerReplicaID == "") {
		return fmt.Errorf("-expect-local-replica-id and -expect-peer-replica-id must be supplied together")
	}
	if config.OzonePlatform != "" && config.OzonePlatform != "wayland" && config.OzonePlatform != "x11" {
		return fmt.Errorf("-ozone-platform must be wayland or x11")
	}
	if _, err := url.ParseRequestURI(config.URL); err != nil {
		return fmt.Errorf("parse -url: %w", err)
	}
	return nil
}

func runBrowserProof(config browserProofConfig) error {
	chromePath, err := exec.LookPath("google-chrome")
	if err != nil {
		return fmt.Errorf("find google-chrome: %w", err)
	}
	profileDirectory, err := os.MkdirTemp("", "grid-dtls-bridge-profile-")
	if err != nil {
		return fmt.Errorf("create isolated Chrome profile: %w", err)
	}
	defer func() {
		if removeErr := os.RemoveAll(profileDirectory); removeErr != nil {
			fmt.Fprintln(os.Stderr, "remove isolated Chrome profile:", removeErr)
		}
	}()
	if err := os.MkdirAll(config.ArtifactDirectory, 0o700); err != nil {
		return fmt.Errorf("create artifact directory: %w", err)
	}
	if err := appendProofEvent(config.ArtifactDirectory, "started"); err != nil {
		return err
	}

	// Intent: Launch an isolated *headed* Chrome window so the two-host proof
	// verifies the normal CodeMirror UI instead of a pre-existing tab or a
	// headless-only DOM. Disable only Chrome's automation-window background
	// throttling so this proof's browser remains an active participant while it
	// waits for its remote peer. Source: DI-pirov.
	allocatorOptions := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(chromePath),
		chromedp.UserDataDir(profileDirectory),
		chromedp.Flag("headless", false),
		chromedp.Flag("no-first-run", true),
		chromedp.Flag("no-default-browser-check", true),
		chromedp.Flag("disable-background-timer-throttling", true),
		chromedp.Flag("disable-backgrounding-occluded-windows", true),
		chromedp.Flag("disable-renderer-backgrounding", true),
		chromedp.WindowSize(1440, 900),
	)
	if config.OzonePlatform != "" {
		allocatorOptions = append(allocatorOptions, chromedp.Flag("ozone-platform", config.OzonePlatform))
	}
	allocatorContext, cancelAllocator := chromedp.NewExecAllocator(context.Background(), allocatorOptions...)
	defer cancelAllocator()
	browserContext, cancelBrowser := chromedp.NewContext(allocatorContext)
	defer cancelBrowser()
	proofContext, cancelProof := context.WithTimeout(browserContext, config.Timeout)
	defer cancelProof()

	injection, err := config.preferenceInjection()
	if err != nil {
		return err
	}
	pageURL := strings.TrimRight(config.URL, "/") + "/?doc=" + url.QueryEscape(config.DocumentID)
	if err := chromedp.Run(proofContext,
		chromedp.ActionFunc(func(ctx context.Context) error {
			_, addErr := page.AddScriptToEvaluateOnNewDocument(injection).Do(ctx)
			return addErr
		}),
		chromedp.Navigate(pageURL),
		chromedp.WaitVisible("#editor .cm-content", chromedp.ByQuery),
	); err != nil {
		return fmt.Errorf("start visible browser session: %w", err)
	}
	if err := appendProofEvent(config.ArtifactDirectory, "dom-visible"); err != nil {
		return err
	}
	// Intent: Tell the two-host runner that this normal CodeMirror page is
	// present before it starts the peer browser. The final proof below—not this
	// launch marker—requires both WebRTC channels, peer identity, cursor, text,
	// and replica persistence; allowing those to establish concurrently avoids
	// serial startup consuming the receiver's acceptance deadline. Source: DI-pirov.
	if config.ReadyFile != "" {
		if err := writeReadyMarker(config.ReadyFile); err != nil {
			return err
		}
		if err := appendProofEvent(config.ArtifactDirectory, "launch-marker-written"); err != nil {
			return err
		}
	}
	readyExpression := browserReadyExpression()
	if config.ExpectLocalReplicaID != "" {
		// Intent: Observe transport and replica identity independently of the
		// red or green status the recovery runner asserts. Source: DI-hubis.
		readyExpression = browserTransportReadyExpression()
	}
	if err := chromedp.Run(proofContext,
		// Intent: chromedp Poll otherwise has an independent 30-second default
		// that can preempt this command's configured two-host proof deadline.
		// Keep the full transport readiness condition bounded by the explicit
		// caller deadline. Source: DI-pirov.
		chromedp.Poll(readyExpression, nil, chromedp.WithPollingInterval(50*time.Millisecond), chromedp.WithPollingTimeout(config.Timeout)),
	); err != nil {
		if config.ExpectLocalReplicaID != "" {
			return fmt.Errorf("fixture setup: wait for visible browser transport: %w", err)
		}
		return fmt.Errorf("wait for visible browser transport: %w", err)
	}
	if err := appendProofEvent(config.ArtifactDirectory, "transport-ready"); err != nil {
		return err
	}
	if config.SetText != "" {
		if err := chromedp.Run(proofContext, chromedp.Evaluate(replaceEditorExpression(config.SetText), nil)); err != nil {
			return fmt.Errorf("replace visible CodeMirror text: %w", err)
		}
		if err := appendProofEvent(config.ArtifactDirectory, "text-set"); err != nil {
			return err
		}
	}
	wantedText := config.ExpectText
	if wantedText == "" && config.SetText != "" {
		wantedText = config.SetText
	}
	condition := proofSatisfiedExpression(config, wantedText)
	if config.ExpectLocalReplicaID != "" {
		condition = "(" + condition + ") && (" + replicaPairExpression(config) + ")"
	}
	conditionErr := chromedp.Run(proofContext, chromedp.Poll(condition, nil, chromedp.WithPollingInterval(75*time.Millisecond), chromedp.WithPollingTimeout(config.Timeout)))
	// Intent: A failed visible acceptance condition must still leave a DOM and
	// screenshot behind. Otherwise a timeout could hide the very UI mismatch
	// the two-host proof is required to expose. Source: DI-pirov.
	captureErr := captureBrowserEvidence(browserContext, config)
	if config.ExpectLocalReplicaID != "" {
		snapshot, err := readBrowserSnapshot(filepath.Join(config.ArtifactDirectory, "browser.json"))
		if err != nil {
			return fmt.Errorf("fixture setup: capture expected replica pair: %w", errors.Join(conditionErr, captureErr, err))
		}
		if !snapshot.matchesReplicaPair(config) {
			return fmt.Errorf("fixture setup: expected local replica %q and peer replica %q, captured %q and %q",
				config.ExpectLocalReplicaID, config.ExpectPeerReplicaID, snapshot.LocalReplicaCID, snapshot.PeerReplicaCID)
		}
	}
	if conditionErr != nil {
		if captureErr != nil {
			return fmt.Errorf("wait for visible proof conditions: %w; capture failure evidence: %v", conditionErr, captureErr)
		}
		return fmt.Errorf("wait for visible proof conditions: %w", conditionErr)
	}
	if err := appendProofEvent(config.ArtifactDirectory, "proof-conditions-satisfied"); err != nil {
		return err
	}
	if captureErr != nil {
		return captureErr
	}

	snapshot, err := readBrowserSnapshot(filepath.Join(config.ArtifactDirectory, "browser.json"))
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("encode proof snapshot: %w", err)
	}
	fmt.Println(string(encoded))
	if closeErr := chromedp.Cancel(browserContext); closeErr != nil {
		return fmt.Errorf("close visible Chrome window: %w", closeErr)
	}
	return nil
}

func writeReadyMarker(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create browser ready-marker directory: %w", err)
	}
	if err := os.WriteFile(path, []byte("ready\n"), 0o600); err != nil {
		return fmt.Errorf("write visible browser ready marker: %w", err)
	}
	return nil
}

func appendProofEvent(directory string, event string) error {
	// Intent: Preserve a compact, timestamped browser lifecycle trace beside the
	// DOM and screenshot artifacts so a two-host timeout can be attributed to
	// page loading, local WebRTC, edit injection, or convergence. Source: DI-pirov.
	path := filepath.Join(directory, "events.jsonl")
	entry, err := json.Marshal(map[string]string{
		"event": event,
		"at":    time.Now().UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return fmt.Errorf("encode browser proof event: %w", err)
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open browser proof event log: %w", err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			fmt.Fprintln(os.Stderr, "close browser proof event log:", closeErr)
		}
	}()
	if _, err := file.Write(append(entry, '\n')); err != nil {
		return fmt.Errorf("write browser proof event: %w", err)
	}
	return nil
}

func captureBrowserEvidence(browserContext context.Context, config browserProofConfig) error {
	evidenceContext, cancelEvidence := context.WithTimeout(browserContext, 10*time.Second)
	defer cancelEvidence()
	var snapshot browserProofSnapshot
	var screenshot []byte
	if err := chromedp.Run(evidenceContext,
		chromedp.Evaluate(snapshotExpression(config.DocumentID), &snapshot),
		chromedp.FullScreenshot(&screenshot, 90),
	); err != nil {
		return fmt.Errorf("capture visible browser evidence: %w", err)
	}
	if err := writeArtifacts(config.ArtifactDirectory, &snapshot, screenshot); err != nil {
		return err
	}
	// Intent: The rendered CodeMirror update can precede the asynchronous local
	// snapshot write. Poll briefly so a genuine browser convergence is not
	// misreported as missing persistence, while retaining the DOM evidence if
	// persistence never catches up. Source: DI-pirov.
	var replicaErr error
	for attempt := 0; attempt < 50; attempt++ {
		replicaErr = addReplicaHash(config.URL, config.DocumentID, &snapshot)
		if replicaErr == nil {
			break
		}
		if attempt < 49 {
			select {
			case <-evidenceContext.Done():
				return fmt.Errorf("wait for local replica snapshot: %w", evidenceContext.Err())
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	if replicaErr != nil {
		return replicaErr
	}
	if err := writeArtifacts(config.ArtifactDirectory, &snapshot, screenshot); err != nil {
		return err
	}
	return nil
}

func readBrowserSnapshot(path string) (browserProofSnapshot, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return browserProofSnapshot{}, fmt.Errorf("read visible browser snapshot: %w", err)
	}
	var snapshot browserProofSnapshot
	if err := json.Unmarshal(contents, &snapshot); err != nil {
		return browserProofSnapshot{}, fmt.Errorf("decode visible browser snapshot: %w", err)
	}
	return snapshot, nil
}

func (config browserProofConfig) preferenceInjection() (string, error) {
	preferences, err := json.Marshal(map[string]string{"displayName": config.DisplayName, "color": config.Color})
	if err != nil {
		return "", fmt.Errorf("encode browser preferences: %w", err)
	}
	participant, err := json.Marshal(config.ParticipantID)
	if err != nil {
		return "", fmt.Errorf("encode browser participant: %w", err)
	}
	return "window.__gridDTLSProofErrors=[];window.__gridDTLSProofChannels={};window.__gridDTLSProofChannelMessages={};window.__gridDTLSProofIntervalTicks={};" +
		"window.addEventListener('error', (event) => window.__gridDTLSProofErrors.push(event.message || 'window error'));" +
		"window.addEventListener('unhandledrejection', (event) => window.__gridDTLSProofErrors.push(String(event.reason || 'unhandled rejection')));" +
		"const originalSetInterval=window.setInterval.bind(window); window.setInterval=function(callback, delay, ...args) { const key=String(delay); return originalSetInterval((...callbackArgs) => { window.__gridDTLSProofIntervalTicks[key]=(window.__gridDTLSProofIntervalTicks[key] || 0)+1; return callback(...callbackArgs); }, delay, ...args); };" +
		"if (window.RTCPeerConnection) { const originalCreateDataChannel=window.RTCPeerConnection.prototype.createDataChannel; window.RTCPeerConnection.prototype.createDataChannel=function(label, options) { const channel=originalCreateDataChannel.call(this, label, options); window.__gridDTLSProofChannels[label]='created'; window.__gridDTLSProofChannelMessages[label]=[]; channel.addEventListener('open', () => { window.__gridDTLSProofChannels[label]='open'; }); channel.addEventListener('message', (event) => { window.__gridDTLSProofChannelMessages[label].push(String(event.data).slice(0, 96)); }); channel.addEventListener('error', () => { window.__gridDTLSProofChannels[label]='error'; }); channel.addEventListener('close', () => { window.__gridDTLSProofChannels[label]='closed'; }); return channel; }; }" +
		"window.sessionStorage.setItem('grid-editor-participant-id', " + string(participant) + ");" +
		"window.localStorage.setItem('grid-editor-phase1-preferences', JSON.stringify(" + string(preferences) + "));", nil
}

func browserReadyExpression() string {
	return "(" + browserTransportReadyExpression() + `) && document.querySelector("#status")?.classList.contains("status-ready")`
}

func browserTransportReadyExpression() string {
	return `(() => {
  const transport = document.querySelector("#transport-mode")?.textContent || "";
  return document.querySelector("#editor .cm-content") !== null &&
    window.__gridDTLSProofChannels?.sync === "open" &&
    window.__gridDTLSProofChannels?.awareness === "open" &&
    transport.includes("browser sync: webrtc") &&
    transport.includes("awareness: webrtc");
})()`
}

func replicaPairExpression(config browserProofConfig) string {
	local, _ := json.Marshal("local replica: " + config.ExpectLocalReplicaID)
	peer, _ := json.Marshal("peer observed replica: " + config.ExpectPeerReplicaID)
	return `document.querySelector("#content-cid")?.textContent === ` + string(local) +
		` && document.querySelector("#peer-replica")?.textContent === ` + string(peer)
}

func (snapshot browserProofSnapshot) matchesReplicaPair(config browserProofConfig) bool {
	return config.ExpectLocalReplicaID != "" && config.ExpectPeerReplicaID != "" &&
		snapshot.LocalReplicaCID == "local replica: "+config.ExpectLocalReplicaID &&
		snapshot.PeerReplicaCID == "peer observed replica: "+config.ExpectPeerReplicaID
}

func replaceEditorExpression(text string) string {
	encoded, _ := json.Marshal(text)
	return `(() => {
  const content = document.querySelector("#editor .cm-content");
  if (!content) throw new Error("CodeMirror content is unavailable");
  content.focus();
  document.execCommand("selectAll", false, null);
  if (!document.execCommand("insertText", false, ` + string(encoded) + `)) {
    throw new Error("CodeMirror text insertion was rejected");
  }
})()`
}

func proofSatisfiedExpression(config browserProofConfig, wantedText string) string {
	payload, _ := json.Marshal(map[string]any{
		"text":                wantedText,
		"peerName":            config.ExpectPeerName,
		"peerColor":           strings.ToLower(config.ExpectPeerColor),
		"requirePeerCursor":   config.RequirePeerCursor,
		"requireConverged":    config.RequireConverged,
		"expectedDisplayName": config.DisplayName,
		"expectedColor":       strings.ToLower(config.Color),
	})
	return `(() => {
  const expected = ` + string(payload) + `;
  const editor = document.querySelector("#editor .cm-content");
  const lines = editor ? [...editor.querySelectorAll(".cm-line")].map((line) => {
    const copy = line.cloneNode(true);
    copy.querySelectorAll(".grid-remote-cursor").forEach((node) => node.remove());
    return copy.textContent || "";
  }) : [];
  const editorText = lines.join("\n");
  if (expected.text && editorText !== expected.text) return false;
  if ((document.querySelector("#display-name")?.value || "") !== expected.expectedDisplayName) return false;
  if ((document.querySelector("#color")?.value || "").toLowerCase() !== expected.expectedColor) return false;
  const badges = document.querySelector("#peer-badges")?.innerHTML || "";
  if (expected.peerName && !badges.includes(expected.peerName)) return false;
  if (expected.peerColor && !badges.toLowerCase().includes(expected.peerColor)) return false;
  if (expected.requirePeerCursor && document.querySelectorAll(".grid-remote-cursor").length === 0) return false;
  if (expected.requireConverged && (!document.querySelector("#convergence")?.classList.contains("status-ready") || document.querySelector("#status")?.classList.contains("status-error") || document.querySelector("#status")?.textContent === "not converged")) return false;
  return true;
})()`
}

func snapshotExpression(documentID string) string {
	encodedDocumentID, _ := json.Marshal(documentID)
	return `(() => {
  const editor = document.querySelector("#editor .cm-content");
  const lines = editor ? [...editor.querySelectorAll(".cm-line")].map((line) => {
    const copy = line.cloneNode(true);
    copy.querySelectorAll(".grid-remote-cursor").forEach((node) => node.remove());
    return copy.textContent || "";
  }) : [];
  return {
    document_id: ` + string(encodedDocumentID) + `,
    editor_text: lines.join("\n"),
    display_name: document.querySelector("#display-name")?.value || "",
    color: document.querySelector("#color")?.value || "",
    peer_badges_html: document.querySelector("#peer-badges")?.innerHTML || "",
    remote_cursor_count: document.querySelectorAll(".grid-remote-cursor").length,
    local_replica_cid: document.querySelector("#content-cid")?.textContent || "",
    peer_replica_cid: document.querySelector("#peer-replica")?.textContent || "",
    convergence_text: document.querySelector("#convergence")?.textContent || "",
    convergence_class: document.querySelector("#convergence")?.className || "",
    status_text: document.querySelector("#status")?.textContent || "",
    status_class: document.querySelector("#status")?.className || "",
    transport_text: document.querySelector("#transport-mode")?.textContent || "",
    revision_text: document.querySelector("#revision")?.textContent || "",
    page_errors: window.__gridDTLSProofErrors || [],
    data_channels: window.__gridDTLSProofChannels || {},
    data_channel_messages: window.__gridDTLSProofChannelMessages || {},
    interval_ticks: window.__gridDTLSProofIntervalTicks || {}
  };
})()`
}

func addReplicaHash(baseURL, documentID string, snapshot *browserProofSnapshot) error {
	response, err := http.Get(strings.TrimRight(baseURL, "/") + "/api/local/documents/" + url.PathEscape(documentID) + "/state")
	if err != nil {
		return fmt.Errorf("read local replica state: %w", err)
	}
	defer func() {
		if closeErr := response.Body.Close(); closeErr != nil {
			fmt.Fprintln(os.Stderr, "close local replica state response:", closeErr)
		}
	}()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("read local replica state: %s", response.Status)
	}
	var state relayState
	if err := json.NewDecoder(response.Body).Decode(&state); err != nil {
		return fmt.Errorf("decode local replica state: %w", err)
	}
	replica, err := base64.StdEncoding.DecodeString(state.ReplicaBase64)
	if err != nil {
		return fmt.Errorf("decode local replica state: %w", err)
	}
	if len(replica) == 0 {
		return fmt.Errorf("local replica state is empty")
	}
	replicaDigest := sha256.Sum256(replica)
	textDigest := sha256.Sum256([]byte(snapshot.EditorText))
	snapshot.ReplicaSHA256 = hex.EncodeToString(replicaDigest[:])
	snapshot.EditorTextSHA256 = hex.EncodeToString(textDigest[:])
	return nil
}

func writeArtifacts(directory string, snapshot *browserProofSnapshot, screenshot []byte) error {
	snapshot.Screenshot = filepath.Join(directory, "browser.png")
	encoded, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return fmt.Errorf("encode artifact snapshot: %w", err)
	}
	if err := os.WriteFile(snapshot.Screenshot, screenshot, 0o600); err != nil {
		return fmt.Errorf("write browser screenshot: %w", err)
	}
	if err := os.WriteFile(filepath.Join(directory, "browser.json"), append(encoded, '\n'), 0o600); err != nil {
		return fmt.Errorf("write browser snapshot: %w", err)
	}
	return nil
}
