package main

// The client check: the probe's guided view, for a person, served when the
// server runs with -guided (a hosted server rather than the harness's). The
// person asks the model for the client check; client_check opens
// guided.html, which walks them through what an app may ask of its host and
// saves its report as they go: as a client_check_report call through the
// host, or, where the host does not pass that on, posted to /probe/report at
// the server's own address. Each run of the check is one file in the reports
// folder, which every save of that run replaces.

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// guidedURI is the client check's page, which client_check names.
	guidedURI = "ui://probe/guided.html"
	// checkReportTool is the tool the page saves its report with.
	checkReportTool = "client_check_report"
	// mostReportBytes is the largest report the server keeps.
	mostReportBytes = 256 << 10
	// keysKept is how many check keys the server remembers, the newest.
	keysKept = 10000
	// mostUserAgent is how much of a User-Agent header the server keeps.
	mostUserAgent = 300
)

// guided is the client check's page.
//
//go:embed guided.html
var guided string

// runID is what a run of the check may be called: the page makes a UUID.
var runID = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)

// GuidedSettings are what the client check's page is told when it is
// served.
type GuidedSettings struct {
	Build string `json:"build"`
	// Listed is the server's own origin: the page draws a picture from it and
	// posts its report there when the host does not pass a tool call on.
	Listed string `json:"listed"`
	// Picture is the picture as a data: address, and PictureURI the same
	// picture as a resource the page reads through the host.
	Picture    string `json:"picture"`
	PictureURI string `json:"picture_uri"`
	ReportTool string `json:"report_tool"`
}

// CheckOutput is client_check's structuredContent. Key ties the page's
// report to the connection the model's call came on, so a report posted
// straight to the server still names the client that opened the check.
type CheckOutput struct {
	Key string `json:"key"`
}

// CheckReportOutput is client_check_report's structuredContent.
type CheckReportOutput struct {
	Saved bool `json:"saved"`
}

// checkStore keeps the reports of the client check, one file per run, and
// the client each check key was handed to.
type checkStore struct {
	dir  string
	mu   sync.Mutex
	keys map[string]keyed
}

type keyed struct {
	client map[string]any
	agent  string
	at     time.Time
}

// SavedReport is a report as the store keeps it.
type SavedReport struct {
	SavedAt time.Time `json:"saved_at"`
	// Via is how the report reached the server: "tool call" or "post".
	Via string `json:"via"`
	// Client is the client's name and version from the connection, as
	// initialize or a request's _meta gave it; empty when neither did.
	Client map[string]any `json:"client,omitempty"`
	// ClientUserAgent is the User-Agent of the MCP client's HTTP request: of
	// the call that saved the report, or, for a report that came by post, of
	// the call that opened the check. Empty over stdio, and where the client
	// sent none.
	ClientUserAgent string         `json:"client_user_agent,omitempty"`
	Report          map[string]any `json:"report"`
}

func newCheckStore(dir string) (*checkStore, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	return &checkStore{dir: dir, keys: map[string]keyed{}}, nil
}

// newKey is a key for one opening of the check, remembered with the client.
func (s *checkStore) newKey(client map[string]any, agent string) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	key := hex.EncodeToString(b)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.keys) >= keysKept {
		oldest, when := "", time.Now()
		for k, v := range s.keys {
			if v.at.Before(when) {
				oldest, when = k, v.at
			}
		}
		delete(s.keys, oldest)
	}
	s.keys[key] = keyed{client: client, agent: agent, at: time.Now()}
	return key
}

func (s *checkStore) clientOf(key string) (map[string]any, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.keys[key].client, s.keys[key].agent
}

// save writes a run's report, replacing its earlier one. The file is
// written beside its place and moved there, so a reader never sees half.
func (s *checkStore) save(report map[string]any, via string, client map[string]any, agent string) error {
	id, _ := report["run_id"].(string)
	if !runID.MatchString(id) {
		return fmt.Errorf("the report's run_id %q is not a run of the check", id)
	}
	if client == nil {
		if key, ok := report["key"].(string); ok {
			client, agent = s.clientOf(key)
		}
	}
	data, err := json.MarshalIndent(SavedReport{SavedAt: time.Now().UTC(), Via: via, Client: client, ClientUserAgent: agent, Report: report}, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > mostReportBytes {
		return fmt.Errorf("the report is larger than %d KiB", mostReportBytes>>10)
	}
	path := filepath.Join(s.dir, id+".json")
	temporary := path + ".part"
	if err := os.WriteFile(temporary, append(data, '\n'), 0o640); err != nil { //nolint:gosec // the reports folder
		return err
	}
	return os.Rename(temporary, path)
}

// handleReport takes a report posted straight to the server.
func (s *checkStore) handleReport(w http.ResponseWriter, r *http.Request) {
	if preflight(w, r) {
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "post a report", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, mostReportBytes+1))
	if err != nil || len(body) > mostReportBytes {
		http.Error(w, "the report is too large", http.StatusRequestEntityTooLarge)
		return
	}
	var report map[string]any
	if err := json.Unmarshal(body, &report); err != nil {
		http.Error(w, "the report is not JSON", http.StatusBadRequest)
		return
	}
	if err := s.save(report, "post", nil, ""); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// clientInfo is the client's name and version as its connection gave them:
// from initialize, or, without a session, from the request's _meta.
func clientInfo(req *mcp.CallToolRequest) map[string]any {
	if req.Session != nil {
		if params := req.Session.InitializeParams(); params != nil && params.ClientInfo != nil {
			info := map[string]any{"name": params.ClientInfo.Name, "version": params.ClientInfo.Version}
			if params.ClientInfo.Title != "" {
				info["title"] = params.ClientInfo.Title
			}
			return info
		}
	}
	if req.Params != nil {
		if info, ok := req.Params.GetMeta()[mcp.MetaKeyClientInfo].(map[string]any); ok {
			return info
		}
	}
	return nil
}

// userAgent is the User-Agent of the HTTP request a call came on: the MCP
// client's own, which may be the app on the person's machine or its vendor's
// service. Empty over stdio. It is cut to a length no client's needs.
func userAgent(req *mcp.CallToolRequest) string {
	if req.Extra == nil {
		return ""
	}
	agent := req.Extra.Header.Get("User-Agent")
	if len(agent) > mostUserAgent {
		agent = agent[:mostUserAgent]
	}
	return agent
}

// guidedMeta is the check's _meta.ui: the clipboard, which a step writes,
// and the policy it asks for, which lets it reach the server's own origin
// and nothing else.
func guidedMeta(listed string) map[string]any {
	ui := map[string]any{"permissions": map[string]any{"clipboardWrite": map[string]any{}}}
	if listed != "" {
		ui["csp"] = map[string]any{"connectDomains": []string{listed}, "resourceDomains": []string{listed}}
	}
	return ui
}

// guidedText is the check's page with its settings written in.
func guidedText(listed string) string {
	settings, _ := json.Marshal(GuidedSettings{ //nolint:errchkjson // plain values
		Build:      build(),
		Listed:     listed,
		Picture:    pictureData,
		PictureURI: showcasePictureURI,
		ReportTool: checkReportTool,
	})
	return strings.Replace(guided, settingsMark, string(settings), 1)
}

// addGuided adds the client check to a server: the model's tool that opens
// it, the tool its page saves with, and the page.
func addGuided(server *mcp.Server, listed string, store *checkStore) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "client_check",
		Title:       "Client check",
		Description: "Open the client check, a short guided tour of what this app lets MCP Apps views do. Call it when the person asks to check their app, or to run the client check.",
		Meta:        mcp.Meta{"ui": map[string]any{"resourceUri": guidedURI}},
	}, func(_ context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, CheckOutput, error) {
		out := CheckOutput{Key: store.newKey(clientInfo(req), userAgent(req))}
		return text("The client check is open. If nothing shows, this app does not show MCP Apps views."), out, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        checkReportTool,
		Description: "Save the client check's report. The check's page calls it; the model need not.",
		Meta:        mcp.Meta{"ui": map[string]any{"resourceUri": guidedURI, "visibility": []string{"app"}}},
	}, func(_ context.Context, req *mcp.CallToolRequest, in ReportInput) (*mcp.CallToolResult, CheckReportOutput, error) {
		if err := store.save(in.Report, "tool call", clientInfo(req), userAgent(req)); err != nil {
			return nil, CheckReportOutput{}, err
		}
		return text("Saved."), CheckReportOutput{Saved: true}, nil
	})

	ui := guidedMeta(listed)
	server.AddResource(&mcp.Resource{
		URI:         guidedURI,
		Name:        "client-check",
		Title:       "The client check",
		Description: "A guided tour of what this app lets MCP Apps views do.",
		MIMEType:    viewMIMEType,
		Meta:        mcp.Meta{"ui": ui},
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
			URI:      req.Params.URI,
			MIMEType: viewMIMEType,
			Text:     guidedText(listed),
			Meta:     mcp.Meta{"ui": ui},
		}}}, nil
	})
}

var errNoReports = errors.New("-guided needs -reports, the folder the client check's reports go to")
