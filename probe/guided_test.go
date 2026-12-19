package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// connectGuided is a client session with a server that serves the client
// check, over streamable HTTP, with the reports folder and the server's web
// address.
func connectGuided(t *testing.T) (*mcp.ClientSession, string, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := newCheckStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	web := httptest.NewServer(httpHandlerWith(listed, store))
	t.Cleanup(web.Close)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "checking-client", Version: "4.2"}, nil).Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: web.URL + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session, dir, web.URL
}

func saved(t *testing.T, dir, run string) SavedReport {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, run+".json")) //nolint:gosec // the test's own folder
	if err != nil {
		t.Fatal(err)
	}
	var got SavedReport
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

// The harness's server has no client check, so its runs list the tools they
// always did; a hosted server adds the check's two tools and its page.
func TestTheClientCheckIsOnlyOnAHostedServer(t *testing.T) {
	plain, err := connect(t, true).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range plain.Tools {
		if strings.HasPrefix(tool.Name, "client_check") {
			t.Errorf("the harness's server lists %s", tool.Name)
		}
	}
	session, _, _ := connectGuided(t)
	tools, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	ui := map[string]any{}
	for _, tool := range tools.Tools {
		ui[tool.Name] = tool.Meta["ui"]
	}
	if got, _ := json.Marshal(ui["client_check"]); string(got) != `{"resourceUri":"ui://probe/guided.html"}` {
		t.Errorf("client_check's _meta.ui is %s", got)
	}
	if got, _ := json.Marshal(ui[checkReportTool]); string(got) != `{"resourceUri":"ui://probe/guided.html","visibility":["app"]}` {
		t.Errorf("%s's _meta.ui is %s", checkReportTool, got)
	}
}

// The page is a view that declares the server's own address, and is told
// its picture, its address and the tool it saves with.
func TestTheClientCheckPage(t *testing.T) {
	session, _, _ := connectGuided(t)
	read, err := session.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: guidedURI})
	if err != nil {
		t.Fatal(err)
	}
	content := read.Contents[0]
	if content.MIMEType != viewMIMEType {
		t.Errorf("the page is %s", content.MIMEType)
	}
	if got, _ := json.Marshal(content.Meta["ui"]); !strings.Contains(string(got), `"connectDomains":["`+listed+`"]`) || !strings.Contains(string(got), "clipboardWrite") {
		t.Errorf("the page's _meta.ui is %s", got)
	}
	for _, want := range []string{`"listed":"` + listed + `"`, `"report_tool":"` + checkReportTool + `"`, `"picture_uri":"` + showcasePictureURI + `"`, `"picture":"data:image/png;base64,`} {
		if !strings.Contains(content.Text, want) {
			t.Errorf("the page's settings lack %s", want)
		}
	}
	// The full screen step's answers, by the ids the results count.
	for _, answer := range []string{"filled", "side_pane", "new_window", "other", "nothing"} {
		if !strings.Contains(content.Text, `["`+answer+`", "`) {
			t.Errorf("the page lacks the answer %s", answer)
		}
	}
	// The answers about the word told to the model, which the page gives
	// itself once it has compared what the person typed.
	for _, answer := range []string{`answered("knew")`, `answered("not_known")`, `["knew", "`, `["not_known", "`, `report.answers.context_via = "typed"`} {
		if !strings.Contains(content.Text, answer) {
			t.Errorf("the page lacks %s", answer)
		}
	}
	if strings.Contains(content.Text, settingsMark) {
		t.Error("the page still holds the settings mark")
	}
}

// A client may give the model a view's text along with a message, so the
// page never draws the word it told the model, nor the word it copied: it
// sends the one in ui/update-model-context, writes the other to the
// clipboard, and otherwise only compares them with what the person typed.
func TestTheClientCheckDrawsNeitherWord(t *testing.T) {
	uses := map[string][]string{
		"word.context":   {`tried("ui/update-model-context", {`, `=== word.context`},
		"word.clipboard": {`navigator.clipboard.writeText(word.clipboard)`, `=== word.clipboard`, `do word.clipboard = pick();`},
	}
	found := map[string]map[string]bool{}
	for number, line := range strings.Split(guided, "\n") {
		code := strings.TrimSpace(line)
		if strings.HasPrefix(code, "//") {
			continue
		}
		for name, allowed := range uses {
			if !strings.Contains(code, name) {
				continue
			}
			use := ""
			for _, a := range allowed {
				if strings.Contains(code, a) {
					use = a
					break
				}
			}
			if use == "" || strings.Contains(code, "el(") {
				t.Errorf("guided.html line %d uses %s for more than sending and comparing it, so the word may reach the view's text: %s", number+1, name, code)
				continue
			}
			if found[name] == nil {
				found[name] = map[string]bool{}
			}
			found[name][use] = true
		}
		// The words under another name would get past the lines above.
		rest := strings.ReplaceAll(code, "=== word.", "")
		for _, alias := range []string{"= word;", "= word.", "(word)", "(word,", ", word)", "...word", "{ word }", "word[", "WORDS["} {
			if strings.Contains(rest, alias) && !strings.Contains(code, "const pick = () => WORDS[") {
				t.Errorf("guided.html line %d gives a word another name (%s): %s", number+1, alias, code)
			}
		}
	}
	// A check that finds no use at all would pass without having looked.
	for name, allowed := range uses {
		for _, a := range allowed {
			if !found[name][a] {
				t.Errorf("guided.html no longer uses %s as %s: update this test to how the page uses the word now", name, a)
			}
		}
	}
	if strings.Contains(guided, "Did it answer") {
		t.Error("guided.html still asks whether the model answered a word that it shows")
	}
}

// A report saved through the host keeps the client's name and version from
// the connection and the User-Agent of its HTTP request, and each save of a
// run replaces the one before.
func TestAReportSavedByToolCall(t *testing.T) {
	session, dir, _ := connectGuided(t)
	ctx := context.Background()
	for saves := 1; saves <= 2; saves++ {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: checkReportTool, Arguments: map[string]any{"report": map[string]any{"run_id": "run-1234abcd", "saves": saves}}})
		if err != nil || result.IsError {
			t.Fatalf("save %d: %v %+v", saves, err, result)
		}
	}
	got := saved(t, dir, "run-1234abcd")
	if got.Via != "tool call" || got.Client["name"] != "checking-client" || got.Client["version"] != "4.2" || got.Report["saves"] != float64(2) ||
		!strings.HasPrefix(got.ClientUserAgent, "Go-http-client/") {
		t.Errorf("the saved report is %+v", got)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(files) != 1 {
		t.Errorf("the folder holds %v", files)
	}
}

// A report posted straight to the server names the client, and the
// User-Agent of its HTTP request, by the key that client_check gave the page.
func TestAReportPostedStraightToTheServer(t *testing.T) {
	session, dir, web := connectGuided(t)
	opened, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "client_check", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	var out CheckOutput
	data, _ := json.Marshal(opened.StructuredContent)
	if err := json.Unmarshal(data, &out); err != nil || len(out.Key) != 24 {
		t.Fatalf("client_check gave %s", data)
	}
	body := `{"run_id":"0b5e2c1a-9d7f-4e3b-8a61-2f4c5d6e7f80","key":"` + out.Key + `","finished":true}`
	response, err := http.Post(web+"/probe/report", "text/plain", strings.NewReader(body)) //nolint:noctx // a test
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNoContent || response.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("the post answered %s, %q", response.Status, response.Header.Get("Access-Control-Allow-Origin"))
	}
	got := saved(t, dir, "0b5e2c1a-9d7f-4e3b-8a61-2f4c5d6e7f80")
	if got.Via != "post" || got.Client["name"] != "checking-client" || got.Report["finished"] != true || !strings.HasPrefix(got.ClientUserAgent, "Go-http-client/") {
		t.Errorf("the saved report is %+v", got)
	}
}

// The server keeps only what is a report of a run: a run_id that could name
// a file elsewhere, a report that is not JSON or one that is too large is
// refused, and nothing is written.
func TestAReportTheServerRefuses(t *testing.T) {
	_, dir, web := connectGuided(t)
	for name, body := range map[string]string{
		"a path":    `{"run_id":"../../etc/passwd"}`,
		"no run":    `{"checks":{}}`,
		"not JSON":  `run_id=abcdefgh`,
		"too large": `{"run_id":"run-1234abcd","filler":"` + strings.Repeat("x", mostReportBytes) + `"}`,
	} {
		response, err := http.Post(web+"/probe/report", "text/plain", strings.NewReader(body)) //nolint:noctx // a test
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode < 400 {
			t.Errorf("%s: the post answered %s", name, response.Status)
		}
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "*")); len(files) != 0 {
		t.Errorf("the folder holds %v", files)
	}
	request, _ := http.NewRequest(http.MethodOptions, web+"/probe/report", nil) //nolint:noctx // a test
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if !strings.Contains(response.Header.Get("Access-Control-Allow-Methods"), "POST") {
		t.Errorf("a preflight allows %q", response.Header.Get("Access-Control-Allow-Methods"))
	}
}

// The page saves the check's revision and what tells one app and surface
// from another, and nothing of the host's that says who the person is.
func TestWhatTheClientCheckSaves(t *testing.T) {
	for _, want := range []string{"check_revision: CHECK_REVISION", "client: surroundings()", "user_agent: navigator.userAgent", "parent_sites: around", "frame_site: site(",
		"platform: context.platform, userAgent: context.userAgent, deviceCapabilities: context.deviceCapabilities }",
		"It saves no conversation and nothing about your account.", "No conversation, and nothing about your account"} {
		if !strings.Contains(guided, want) {
			t.Errorf("guided.html lacks %s", want)
		}
	}
	// The host's context is saved field by field, never whole, and without
	// the fields about the person.
	for _, unwanted := range []string{"host_context: context,", "context.locale", "context.timeZone", "context.toolInfo", "navigator.language", "Intl.DateTimeFormat", "screen.width", "document.referrer", ".cookie"} {
		if strings.Contains(guided, unwanted) {
			t.Errorf("guided.html holds %s, which would save more of the person than the page says", unwanted)
		}
	}
}

func TestGuidedNeedsAReportsFolder(t *testing.T) {
	if err := run("", "", true, ""); !errors.Is(err, errNoReports) {
		t.Errorf("-guided without -reports gave %v", err)
	}
}

// The results add the saved reports up by client, host and month, and for
// each app the reports tell apart, and give away no run id, no person's own
// browser and no note.
func TestTheResultsAddUp(t *testing.T) {
	session, _, web := connectGuided(t)
	ctx := context.Background()
	report := func(run string, finished bool, answer string) map[string]any {
		return map[string]any{
			"run_id": run, "finished": finished,
			"client":     map[string]any{"user_agent": "Mozilla/5.0 (a browser of one person)"},
			"initialize": map[string]any{"host_info": map[string]any{"name": "Host", "version": "1.0.0"}},
			"checks":     map[string]any{"tools_call": map[string]any{"status": "works"}},
			"presses":    map[string]any{"fullscreen": map[string]any{"status": "works"}},
			"answers":    map[string]any{"fullscreen": answer},
		}
	}
	noted := report("run-cccccccc", false, "filled")
	noted["notes"] = map[string]any{"message": "It asked me first: a private remark"}
	// What the step about the word told to the model saves: the answer the
	// page gave after comparing, and the way the question was asked.
	noted["answers"] = map[string]any{"fullscreen": "filled", "context": "knew", "context_via": "typed"}
	unknown := report("run-bbbbbbbb", false, "nothing")
	unknown["answers"] = map[string]any{"fullscreen": "nothing", "context": "not_known", "context_via": "message"}
	for _, r := range []map[string]any{report("run-aaaaaaaa", true, "filled"), unknown, noted,
		report("run-dddddddd", false, "side_pane"), report("run-eeeeeeee", false, "new_window"), report("run-ffffffff", false, "other")} {
		if _, err := session.CallTool(ctx, &mcp.CallToolParams{Name: checkReportTool, Arguments: map[string]any{"report": r}}); err != nil {
			t.Fatal(err)
		}
	}
	response, err := http.Get(web + "/results.json") //nolint:noctx // a test
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	_ = response.Body.Close()
	var results Results
	if err := json.Unmarshal(body, &results); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	if results.Shape != resultsShape || len(results.Groups) != 1 {
		t.Fatalf("the results are %s", body)
	}
	group := results.Groups[0]
	if group.Client != "checking-client 4.2" || group.Host != "Host 1.0.0" || group.Runs != 6 || group.Finished != 1 || group.Notes != 1 ||
		group.Checks["tools_call"]["works"] != 6 || group.Presses["fullscreen"]["works"] != 6 ||
		group.Answers["fullscreen"]["filled"] != 2 || group.Answers["fullscreen"]["nothing"] != 1 ||
		group.Answers["fullscreen"]["side_pane"] != 1 || group.Answers["fullscreen"]["new_window"] != 1 || group.Answers["fullscreen"]["other"] != 1 ||
		group.Answers["context"]["knew"] != 1 || group.Answers["context"]["not_known"] != 1 ||
		group.Answers["context_via"]["typed"] != 1 || group.Answers["context_via"]["message"] != 1 ||
		group.Via["tool call"] != 6 {
		t.Errorf("the group is %+v", group)
	}
	for _, private := range []string{"run-aaaaaaaa", "Mozilla", "user_agent", "private remark", "a browser of one person"} {
		if strings.Contains(string(body), private) {
			t.Errorf("the results give away %q", private)
		}
	}
	if client := results.Clients[0]; len(results.Clients) != 1 || client.Label != "Host, surface not known" || client.Runs != 6 || client.Finished != 1 {
		t.Errorf("the clients are %+v", results.Clients)
	}
	page, err := http.Get(web + "/results") //nolint:noctx // a test
	if err != nil {
		t.Fatal(err)
	}
	html, _ := io.ReadAll(page.Body)
	_ = page.Body.Close()
	if !strings.Contains(string(html), "<code>checking-client 4.2</code>") || !strings.Contains(string(html), `It filled the window <span class="n">2 of 6</span>`) || !strings.Contains(string(html), "1 left a note") {
		t.Errorf("the page does not show the group: %s", html)
	}
}

// The bundle's manifest (manifest.json), which a release packs with the
// server (the harness's release bundle), names every tool the server lists
// when it starts as the manifest starts it, with the client check, and each
// tool's description, and names no other.
func TestTheBundlesManifestNamesTheServersTools(t *testing.T) {
	data, err := os.ReadFile("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Server struct {
			MCPConfig struct {
				Args []string `json:"args"`
			} `json:"mcp_config"`
		} `json:"server"`
		Tools []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"tools"`
		UserConfig map[string]struct {
			Type     string `json:"type"`
			Required bool   `json:"required"`
		} `json:"user_config"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(manifest.Server.MCPConfig.Args, " "), "-guided -reports ${user_config.reports}"; got != want {
		t.Fatalf("the manifest starts the server with %q, want %q: the tools below are those of a server with the client check", got, want)
	}
	if setting := manifest.UserConfig["reports"]; setting.Type != "directory" || !setting.Required {
		t.Errorf("the manifest's setting reports is %+v, want a directory that is required, because -guided needs -reports", setting)
	}
	session, _, _ := connectGuided(t)
	listed, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	served := map[string]string{}
	for _, tool := range listed.Tools {
		served[tool.Name] = tool.Description
	}
	named := map[string]bool{}
	for _, tool := range manifest.Tools {
		named[tool.Name] = true
		description, ok := served[tool.Name]
		switch {
		case !ok:
			t.Errorf("manifest.json names the tool %s, which the server does not list", tool.Name)
		case description != tool.Description:
			t.Errorf("manifest.json describes %s as %q, and the server as %q", tool.Name, tool.Description, description)
		}
	}
	for name := range served {
		if !named[name] {
			t.Errorf("the server lists the tool %s, which manifest.json does not name", name)
		}
	}
}
