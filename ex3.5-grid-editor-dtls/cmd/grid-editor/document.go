package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/computerscienceiscool/grid-examples/ex3.5-grid-editor-dtls/service"
)

// stringValues collects repeatable generic CLI metadata options without
// introducing importer-specific meanings. Source: DI-gofup.
type stringValues []string

func (values *stringValues) String() string         { return strings.Join(*values, ",") }
func (values *stringValues) Set(value string) error { *values = append(*values, value); return nil }

// Intent: Keep document lifecycle automation generic and separated from the
// browser's local workflow helpers, so imports create normal shared documents.
// Source: DI-gofup.
func documentMain(arguments []string) {
	if len(arguments) == 0 {
		documentUsage(os.Stderr)
		os.Exit(64)
	}
	switch arguments[0] {
	case "import", "create":
		documentCreate(arguments[0], arguments[1:])
	case "show":
		documentShow(arguments[1:])
	case "list":
		documentList(arguments[1:])
	case "open":
		documentOpen(arguments[1:])
	case "snapshot":
		documentSnapshot(arguments[1:])
	case "export":
		documentExport(arguments[1:])
	default:
		documentUsage(os.Stderr)
		os.Exit(64)
	}
}

func documentUsage(writer io.Writer) {
	if _, err := fmt.Fprintln(writer, "usage: grid-editor document {import|create|show|list|open|snapshot|export}"); err != nil {
		log.Printf("write document usage: %v", err)
	}
}

func documentBaseURL(flags *flag.FlagSet) *string {
	defaultURL := os.Getenv("GRID_EDITOR_URL")
	if defaultURL == "" {
		defaultURL = "http://127.0.0.1:7025"
	}
	return flags.String("url", defaultURL, "Grid Editor base URL")
}

func documentCreate(command string, arguments []string) {
	flags := flag.NewFlagSet(command, flag.ExitOnError)
	baseURL := documentBaseURL(flags)
	input := flags.String("input", "", "input path or - for stdin")
	title := flags.String("title", "", "document title")
	format := flags.String("format", "", "markdown or text")
	description := flags.String("description", "", "generic description")
	idempotencyKey := flags.String("idempotency-key", "", "opaque retry key")
	token := flags.String("token", "", "short-lived mutation capability")
	participantID := flags.String("participant-id", "", "DataTracker-authorized participant ID")
	jsonOutput := flags.Bool("json", false, "write one JSON result")
	openBrowser := flags.Bool("open", false, "open created document in browser")
	dryRun := flags.Bool("dry-run", false, "validate input without mutation")
	var tags, collections stringValues
	flags.Var(&tags, "tag", "generic tag (repeatable)")
	flags.Var(&collections, "collection", "generic collection (repeatable)")
	if err := flags.Parse(arguments); err != nil {
		fatalDocument(err.Error())
	}
	if *input == "" || *title == "" {
		fatalDocument("--input and --title are required")
	}
	contents, selectedFormat, err := readDocumentInput(*input, *format)
	if err != nil {
		fatalDocument(err.Error())
	}
	validationRequest := service.DocumentCreateRequest{Title: *title, Format: selectedFormat, Content: contents, Description: *description, Tags: []string(tags), Collections: []string(collections), IdempotencyKey: *idempotencyKey}
	request := map[string]any{"title": *title, "format": selectedFormat, "content": string(contents), "description": *description, "tags": []string(tags), "collections": []string(collections)}
	if *dryRun {
		if err := service.ValidateDocumentCreateRequest(validationRequest); err != nil {
			fatalDocument(err.Error())
		}
		if *jsonOutput {
			writeDocumentJSON(map[string]any{"valid": true, "bytes": len(contents), "format": selectedFormat})
		} else {
			if _, err := fmt.Fprintf(os.Stdout, "valid %d-byte %s document\n", len(contents), selectedFormat); err != nil {
				fatalDocument(fmt.Sprintf("write validation: %v", err))
			}
		}
		return
	}
	response, err := documentJSONRequest(http.MethodPost, strings.TrimRight(*baseURL, "/")+"/api/documents", request, *idempotencyKey, *token, *participantID)
	if err != nil {
		fatalDocument(err.Error())
	}
	defer closeDocumentResponse(response.Body)
	if response.StatusCode != http.StatusCreated && response.StatusCode != http.StatusOK {
		fatalDocument(readDocumentError(response))
	}
	var result map[string]any
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		fatalDocument(fmt.Sprintf("decode create result: %v", err))
	}
	if *openBrowser {
		url, _ := result["editor_url"].(string)
		if url == "" {
			fatalDocument("create result omitted editor_url")
		}
		if err := exec.Command("xdg-open", url).Start(); err != nil {
			fatalDocument(fmt.Sprintf("open browser: %v", err))
		}
	}
	if *jsonOutput {
		writeDocumentJSON(result)
		return
	}
	if _, err := fmt.Fprintln(os.Stdout, result["editor_url"]); err != nil {
		fatalDocument(fmt.Sprintf("write editor URL: %v", err))
	}
}

func readDocumentInput(path, requestedFormat string) ([]byte, string, error) {
	format := requestedFormat
	if format != "" && format != "markdown" && format != "text" {
		return nil, "", fmt.Errorf("--format must be markdown or text")
	}
	var contents []byte
	var err error
	if path == "-" {
		contents, err = io.ReadAll(os.Stdin)
	} else {
		contents, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, "", err
	}
	if format == "" {
		if strings.HasSuffix(strings.ToLower(path), ".md") {
			format = "markdown"
		} else {
			return nil, "", fmt.Errorf("--format is required for stdin and extensionless input")
		}
	}
	return contents, format, nil
}

func documentShow(arguments []string) {
	flags := flag.NewFlagSet("show", flag.ExitOnError)
	baseURL := documentBaseURL(flags)
	id := flags.String("id", "", "document ID")
	token := flags.String("token", "", "short-lived document read capability")
	participantID := flags.String("participant-id", "", "DataTracker-authorized participant ID")
	jsonOutput := flags.Bool("json", false, "write one JSON result")
	if err := flags.Parse(arguments); err != nil {
		fatalDocument(err.Error())
	}
	if *id == "" {
		fatalDocument("--id is required")
	}
	documentRead(strings.TrimRight(*baseURL, "/")+"/api/documents/"+url.PathEscape(*id), *token, *participantID, *jsonOutput)
}

func documentList(arguments []string) {
	flags := flag.NewFlagSet("list", flag.ExitOnError)
	baseURL := documentBaseURL(flags)
	query := flags.String("query", "", "search text")
	tag := flags.String("tag", "", "tag")
	collection := flags.String("collection", "", "collection")
	includeArchived := flags.Bool("include-archived", false, "include archived documents")
	limit := flags.Int("limit", 64, "result limit")
	token := flags.String("token", "", "short-lived document read capability")
	participantID := flags.String("participant-id", "", "DataTracker-authorized participant ID")
	jsonOutput := flags.Bool("json", false, "write one JSON result")
	if err := flags.Parse(arguments); err != nil {
		fatalDocument(err.Error())
	}
	endpoint := fmt.Sprintf("%s/api/documents?query=%s&tag=%s&collection=%s&include_archived=%t&limit=%d", strings.TrimRight(*baseURL, "/"), url.QueryEscape(*query), url.QueryEscape(*tag), url.QueryEscape(*collection), *includeArchived, *limit)
	documentRead(endpoint, *token, *participantID, *jsonOutput)
}

func documentOpen(arguments []string) {
	flags := flag.NewFlagSet("open", flag.ExitOnError)
	baseURL := documentBaseURL(flags)
	id := flags.String("id", "", "document ID")
	browser := flags.Bool("browser", false, "launch browser")
	if err := flags.Parse(arguments); err != nil {
		fatalDocument(err.Error())
	}
	if *id == "" || !*browser {
		fatalDocument("--id and --browser are required")
	}
	endpoint := strings.TrimRight(*baseURL, "/") + "/?doc=" + url.QueryEscape(*id)
	if err := exec.Command("xdg-open", endpoint).Start(); err != nil {
		fatalDocument(fmt.Sprintf("open browser: %v", err))
	}
}

func documentSnapshot(arguments []string) {
	if len(arguments) == 0 {
		fatalDocument("snapshot requires create or list")
	}
	switch arguments[0] {
	case "create":
		flags := flag.NewFlagSet("snapshot create", flag.ExitOnError)
		baseURL := documentBaseURL(flags)
		id := flags.String("id", "", "document ID")
		label := flags.String("label", "", "snapshot label")
		token := flags.String("token", "", "short-lived mutation capability")
		participantID := flags.String("participant-id", "", "DataTracker-authorized participant ID")
		jsonOutput := flags.Bool("json", false, "write one JSON result")
		if err := flags.Parse(arguments[1:]); err != nil {
			fatalDocument(err.Error())
		}
		if *id == "" || *label == "" {
			fatalDocument("--id and --label are required")
		}
		response, err := documentJSONRequest(http.MethodPost, strings.TrimRight(*baseURL, "/")+"/api/documents/"+url.PathEscape(*id)+"/snapshots", map[string]string{"label": *label}, "", *token, *participantID)
		if err != nil {
			fatalDocument(err.Error())
		}
		defer closeDocumentResponse(response.Body)
		if response.StatusCode != http.StatusCreated {
			fatalDocument(readDocumentError(response))
		}
		var result map[string]any
		if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
			fatalDocument(fmt.Sprintf("decode snapshot result: %v", err))
		}
		if *jsonOutput {
			writeDocumentJSON(result)
			return
		}
		if _, err := fmt.Fprintln(os.Stdout, result["snapshot_url"]); err != nil {
			fatalDocument(fmt.Sprintf("write snapshot URL: %v", err))
		}
	case "list":
		flags := flag.NewFlagSet("snapshot list", flag.ExitOnError)
		baseURL := documentBaseURL(flags)
		id := flags.String("id", "", "document ID")
		token := flags.String("token", "", "short-lived document read capability")
		participantID := flags.String("participant-id", "", "DataTracker-authorized participant ID")
		jsonOutput := flags.Bool("json", false, "write one JSON result")
		if err := flags.Parse(arguments[1:]); err != nil {
			fatalDocument(err.Error())
		}
		if *id == "" {
			fatalDocument("--id is required")
		}
		documentRead(strings.TrimRight(*baseURL, "/")+"/api/documents/"+url.PathEscape(*id)+"/snapshots", *token, *participantID, *jsonOutput)
	default:
		fatalDocument("snapshot requires create or list")
	}
}

func documentExport(arguments []string) {
	flags := flag.NewFlagSet("export", flag.ExitOnError)
	baseURL := documentBaseURL(flags)
	snapshot := flags.String("snapshot", "", "snapshot ID or URL")
	format := flags.String("format", "", "markdown, text, or html")
	output := flags.String("output", "", "output path or -")
	token := flags.String("token", "", "short-lived document read capability")
	participantID := flags.String("participant-id", "", "DataTracker-authorized participant ID")
	jsonOutput := flags.Bool("json", false, "write one JSON result")
	if err := flags.Parse(arguments); err != nil {
		fatalDocument(err.Error())
	}
	if *snapshot == "" || *format == "" || *output == "" {
		fatalDocument("--snapshot, --format, and --output are required")
	}
	if *output == "-" && *jsonOutput {
		fatalDocument("--output - cannot be combined with --json")
	}
	endpoint, err := documentExportEndpoint(*baseURL, *snapshot, *format)
	if err != nil {
		fatalDocument(err.Error())
	}
	response, err := documentGET(endpoint, *token, *participantID)
	if err != nil {
		fatalDocument(err.Error())
	}
	defer closeDocumentResponse(response.Body)
	if response.StatusCode != http.StatusOK {
		fatalDocument(readDocumentError(response))
	}
	contents, err := io.ReadAll(response.Body)
	if err != nil {
		fatalDocument(fmt.Sprintf("read export: %v", err))
	}
	if *output == "-" {
		if _, err := os.Stdout.Write(contents); err != nil {
			fatalDocument(fmt.Sprintf("write stdout: %v", err))
		}
		return
	}
	if err := writeDocumentFileAtomically(*output, contents); err != nil {
		fatalDocument(err.Error())
	}
	if *jsonOutput {
		writeDocumentJSON(map[string]any{"output": *output, "bytes": len(contents), "format": *format})
	}
}

func documentExportEndpoint(baseURL, snapshot, format string) (string, error) {
	if !strings.Contains(snapshot, "://") {
		return strings.TrimRight(baseURL, "/") + "/api/snapshots/" + url.PathEscape(snapshot) + "/export?format=" + url.QueryEscape(format), nil
	}
	parsed, err := url.Parse(snapshot)
	if err != nil {
		return "", fmt.Errorf("parse snapshot URL: %w", err)
	}
	if parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("snapshot URL must be absolute")
	}
	if !strings.HasSuffix(parsed.Path, "/export") {
		parsed.Path = strings.TrimRight(parsed.Path, "/") + "/export"
	}
	query := parsed.Query()
	query.Set("format", format)
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func documentRead(endpoint, token, participantID string, jsonOutput bool) {
	response, err := documentGET(endpoint, token, participantID)
	if err != nil {
		fatalDocument(err.Error())
	}
	defer closeDocumentResponse(response.Body)
	if response.StatusCode != http.StatusOK {
		fatalDocument(readDocumentError(response))
	}
	var result any
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		fatalDocument(fmt.Sprintf("decode result: %v", err))
	}
	if jsonOutput {
		writeDocumentJSON(result)
		return
	}
	writeDocumentJSON(result)
}

func documentGET(endpoint, token, participantID string) (*http.Response, error) {
	request, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if participantID != "" {
		request.Header.Set("X-Grid-Participant-ID", participantID)
	}
	return http.DefaultClient.Do(request)
}

func documentJSONRequest(method, endpoint string, value any, idempotencyKey, token, participantID string) (*http.Response, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequest(method, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	if idempotencyKey != "" {
		request.Header.Set("Idempotency-Key", idempotencyKey)
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if participantID != "" {
		request.Header.Set("X-Grid-Participant-ID", participantID)
	}
	return http.DefaultClient.Do(request)
}

func writeDocumentFileAtomically(path string, contents []byte) error {
	directory := filepath.Dir(path)
	temporary, err := os.CreateTemp(directory, ".grid-editor-export-*")
	if err != nil {
		return fmt.Errorf("create export temp file: %w", err)
	}
	temporaryPath := temporary.Name()
	if _, err := temporary.Write(contents); err != nil {
		closeErr := temporary.Close()
		removeErr := os.Remove(temporaryPath)
		return fmt.Errorf("write export: %w (close temporary: %v; remove temporary: %v)", err, closeErr, removeErr)
	}
	if err := temporary.Close(); err != nil {
		removeErr := os.Remove(temporaryPath)
		return fmt.Errorf("close export: %w (remove temporary: %v)", err, removeErr)
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		removeErr := os.Remove(temporaryPath)
		return fmt.Errorf("commit export: %w (remove temporary: %v)", err, removeErr)
	}
	return nil
}

func readDocumentError(response *http.Response) string {
	contents, err := io.ReadAll(response.Body)
	if err != nil {
		return fmt.Sprintf("read response error: %v", err)
	}
	return strings.TrimSpace(string(contents))
}
func writeDocumentJSON(value any) {
	if err := json.NewEncoder(os.Stdout).Encode(value); err != nil {
		fatalDocument(fmt.Sprintf("write json: %v", err))
	}
}
func fatalDocument(message string) {
	if _, err := fmt.Fprintln(os.Stderr, message); err != nil {
		log.Printf("write document error: %v", err)
	}
	os.Exit(1)
}

func closeDocumentResponse(body io.Closer) {
	if err := body.Close(); err != nil {
		log.Printf("close document HTTP response: %v", err)
	}
}
