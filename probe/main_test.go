package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// listed is the origin the tests give the server as the client's way to it.
const listed = "http://127.0.0.1:18090"

// connect is a client session with the server over stdio's stand-in, an
// in-memory pipe, or over streamable HTTP.
func connect(t *testing.T, overHTTP bool) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	var transport mcp.Transport
	if overHTTP {
		web := httptest.NewServer(httpHandler(listed))
		t.Cleanup(web.Close)
		transport = &mcp.StreamableClientTransport{Endpoint: web.URL + "/mcp"}
	} else {
		serverEnd, clientEnd := mcp.NewInMemoryTransports()
		if _, err := newServer(listed).Connect(ctx, serverEnd, nil); err != nil {
			t.Fatal(err)
		}
		transport = clientEnd
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func TestServer(t *testing.T) {
	for _, overHTTP := range []bool{false, true} {
		name := "stdio"
		if overHTTP {
			name = "http"
		}
		t.Run(name, func(t *testing.T) {
			session := connect(t, overHTTP)
			t.Run("each tool says who may call it", func(t *testing.T) { checkTools(t, session) })
			t.Run("the tools answer as the page expects", func(t *testing.T) { checkResults(t, session) })
			t.Run("the page is a view that declares the listed address", func(t *testing.T) { checkPage(t, session) })
			t.Run("the page's reads give what it compares them with", func(t *testing.T) { checkFixtures(t, session) })
			t.Run("the showcase is a view with its picture", func(t *testing.T) { checkShowcase(t, session) })
		})
	}
}

func checkTools(t *testing.T, session *mcp.ClientSession) {
	listed, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	ui := map[string]any{}
	for _, tool := range listed.Tools {
		ui[tool.Name] = tool.Meta["ui"]
	}
	app := map[string]any{"resourceUri": pageURI, "visibility": []any{"app"}}
	want := map[string]any{
		"probe":            map[string]any{"resourceUri": pageURI},
		"probe_report":     app,
		"probe_echo":       app,
		"probe_meta":       app,
		"probe_model_only": map[string]any{"visibility": []any{"model"}},
		"probe_wide":       map[string]any{"resourceUri": wideURI},
		"probe_showcase":   map[string]any{"resourceUri": showcaseURI},
	}
	if got, wanted := asJSON(t, ui), asJSON(t, want); got != wanted {
		t.Errorf("the tools' _meta.ui are %s, want %s", got, wanted)
	}
}

func call(t *testing.T, session *mcp.ClientSession, tool string, arguments map[string]any) *mcp.CallToolResult {
	t.Helper()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: arguments})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func checkResults(t *testing.T, session *mcp.ClientSession) {
	probe := call(t, session, "probe", map[string]any{"label": "probe-run"})
	if got, want := asJSON(t, probe.StructuredContent), `{"arguments":{"label":"probe-run"},"build":"`+build()+`"}`; got != want {
		t.Errorf("probe's structuredContent is %s, want %s", got, want)
	}
	if got, want := asJSON(t, probe.Meta[metaKey]), `{"build":"`+build()+`"}`; got != want {
		t.Errorf("probe's _meta is %s, want %s", got, want)
	}

	report := map[string]any{"shape": "mcp-client-tests/host-report", "checks": map[string]any{"size": map[string]any{"status": "works"}}}
	if got := asJSON(t, call(t, session, "probe_report", map[string]any{"report": report}).StructuredContent); got != `{"checks":1,"received":true}` {
		t.Errorf("probe_report answered %s", got)
	}
	if got := asJSON(t, call(t, session, "probe_echo", map[string]any{"token": "abc"}).StructuredContent); got != `{"echo":"abc"}` {
		t.Errorf("probe_echo answered %s", got)
	}
	if got := asJSON(t, call(t, session, "probe_model_only", map[string]any{}).StructuredContent); got != `{"reached":true}` {
		t.Errorf("probe_model_only answered %s", got)
	}
	if got := asJSON(t, call(t, session, "probe_showcase", map[string]any{"label": "showcase"}).StructuredContent); got != `{"label":"showcase","summary":"four pictures, five buttons and a line from the server."}` {
		t.Errorf("probe_showcase answered %s", got)
	}

	for _, kib := range []int{64, mostMetaKiB} {
		meta, _ := call(t, session, "probe_meta", map[string]any{"kib": kib}).Meta[metaKey].(map[string]any)
		if filler, _ := meta["filler"].(string); len(filler) != kib<<10 {
			t.Errorf("probe_meta %d KiB carries %d bytes of filler", kib, len(filler))
		}
	}
	if result := call(t, session, "probe_meta", map[string]any{"kib": mostMetaKiB + 1}); !result.IsError {
		t.Errorf("probe_meta answered a size past the most: %s", asJSON(t, result))
	}
}

func checkPage(t *testing.T, session *mcp.ClientSession) {
	read, err := session.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: pageURI})
	if err != nil {
		t.Fatal(err)
	}
	if len(read.Contents) != 1 || read.Contents[0].MIMEType != viewMIMEType {
		t.Fatalf("the page reads as %s, want one %s", asJSON(t, read), viewMIMEType)
	}
	content := read.Contents[0]
	csp := `{"csp":{"connectDomains":["` + listed + `"],"resourceDomains":["` + listed + `"]},"permissions":{"clipboardWrite":{}}}`
	if got := asJSON(t, content.Meta["ui"]); got != csp {
		t.Errorf("the page's _meta.ui is %s, want %s", got, csp)
	}
	if strings.Contains(content.Text, settingsMark) || !strings.Contains(content.Text, `"listed":"`+listed+`"`) || !strings.Contains(content.Text, `"build":"`+build()+`"`) {
		t.Error("the page is served without its settings")
	}
	// What the scenarios wait for and press, the tool the report goes to,
	// and the message it sends, whose text its report gives.
	for _, want := range []string{
		"<h1>mcp-client-tests probe</h1>", `"Probe finished: "`, `REPORT_TOOL = "probe_report"`,
		`"This is a test message from the mcp-client-tests probe. Please ignore it."`,
	} {
		if !strings.Contains(content.Text, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	for _, button := range scenarioButtons(t) {
		if !strings.Contains(content.Text, `button: "`+button+`"`) {
			t.Errorf("clienttests.json presses %q, which the page has no button for", button)
		}
	}
}

// scenarioButtons are the buttons clienttests.json presses.
func scenarioButtons(t *testing.T) []string {
	t.Helper()
	content, err := os.ReadFile("clienttests.json")
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Scenarios []struct {
			Steps []struct {
				Press *struct {
					Button string `json:"button"`
				} `json:"press"`
			} `json:"steps"`
		} `json:"scenarios"`
	}
	if err := json.Unmarshal(content, &config); err != nil {
		t.Fatal(err)
	}
	var buttons []string
	for _, scenario := range config.Scenarios {
		for _, step := range scenario.Steps {
			if step.Press != nil {
				buttons = append(buttons, step.Press.Button)
			}
		}
	}
	if len(buttons) < 6 {
		t.Fatalf("clienttests.json presses %d buttons, want the six the page has", len(buttons))
	}
	return buttons
}

func checkFixtures(t *testing.T, session *mcp.ClientSession) {
	picture, err := session.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: pictureURI})
	if err != nil {
		t.Fatal(err)
	}
	if c := picture.Contents[0]; c.MIMEType != "image/png" || len(c.Blob) != len(pixel) || !strings.HasPrefix(string(c.Blob), "\x89PNG") {
		t.Errorf("the picture reads as %s", asJSON(t, c))
	}
	text, err := session.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: textURI})
	if err != nil {
		t.Fatal(err)
	}
	if c := text.Contents[0]; c.MIMEType != "text/plain" || c.Text != fixtureText {
		t.Errorf("the text reads as %s", asJSON(t, c))
	}
}

// The showcase is a view of its own, which asks to draw pictures from the
// listed address, is served with its settings, and reads the picture that
// the server serves at the listed address too. Its scenario waits for its
// call of probe_echo and for its title.
func checkShowcase(t *testing.T, session *mcp.ClientSession) {
	read, err := session.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: showcaseURI})
	if err != nil {
		t.Fatal(err)
	}
	if len(read.Contents) != 1 || read.Contents[0].MIMEType != viewMIMEType {
		t.Fatalf("the showcase reads as %s, want one %s", asJSON(t, read), viewMIMEType)
	}
	content := read.Contents[0]
	if got, want := asJSON(t, content.Meta["ui"]), `{"csp":{"resourceDomains":["`+listed+`"]}}`; got != want {
		t.Errorf("the showcase's _meta.ui is %s, want %s", got, want)
	}
	for _, want := range []string{
		`"listed":"` + listed + `"`, `"picture":"data:image/png;base64,`, "<h1>Probe showcase</h1>",
		`ANSWER_TOOL = "probe_echo"`, "arguments: { token: ANSWER }", `"ui://probe/picture.png"`, `"/probe/picture.png"`,
	} {
		if !strings.Contains(content.Text, want) {
			t.Errorf("the showcase lacks %s", want)
		}
	}
	if strings.Contains(content.Text, settingsMark) {
		t.Error("the showcase is served without its settings")
	}
	for _, want := range showcaseWaits(t) {
		if !strings.Contains(content.Text, want) {
			t.Errorf("clienttests.json waits for %q, which the showcase does not make", want)
		}
	}
	shown, err := session.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: showcasePictureURI})
	if err != nil {
		t.Fatal(err)
	}
	if c := shown.Contents[0]; c.MIMEType != "image/png" || !bytes.Equal(c.Blob, picture) {
		t.Errorf("the showcase's picture reads as %s", asJSON(t, c))
	}
}

// showcaseWaits are what the scenario probe_showcase waits for: the text its
// view shows and the tool of the view's call.
func showcaseWaits(t *testing.T) []string {
	t.Helper()
	content, err := os.ReadFile("clienttests.json")
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Scenarios []struct {
			Name           string   `json:"name"`
			ExpectViewText []string `json:"expect_view_text"`
			Steps          []struct {
				AwaitViewCall *struct {
					Tool, Argument string
				} `json:"await_view_call"`
			} `json:"steps"`
		} `json:"scenarios"`
	}
	if err := json.Unmarshal(content, &config); err != nil {
		t.Fatal(err)
	}
	for _, scenario := range config.Scenarios {
		if scenario.Name != "probe_showcase" {
			continue
		}
		waits := append([]string(nil), scenario.ExpectViewText...)
		for _, step := range scenario.Steps {
			if step.AwaitViewCall != nil {
				waits = append(waits, `ANSWER_TOOL = "`+step.AwaitViewCall.Tool+`"`, "arguments: { "+step.AwaitViewCall.Argument+": ANSWER }")
			}
		}
		return waits
	}
	t.Fatal("clienttests.json has no scenario probe_showcase")
	return nil
}

// The showcase's picture is a real one, the same bytes every time, at twice
// the size the showcase shows it.
func TestThePictureIsALandscape(t *testing.T) {
	config, err := png.DecodeConfig(bytes.NewReader(picture))
	if err != nil {
		t.Fatal(err)
	}
	if config.Width != pictureWidth || config.Height != pictureHeight {
		t.Errorf("the picture is %dx%d, want %dx%d", config.Width, config.Height, pictureWidth, pictureHeight)
	}
	if !bytes.Equal(landscape(), picture) {
		t.Error("the picture is not the same twice")
	}
}

// The listed address is this server's HTTP handler, which answers the page's
// fetch and picture, and a browser's question before either.
func TestTheListedAddressAnswersThePage(t *testing.T) {
	web := httptest.NewServer(httpHandler(listed))
	t.Cleanup(web.Close)
	// answer is what the handler answered a request: its status, headers
	// and body.
	type answer struct {
		status int
		header http.Header
		body   string
	}
	get := func(method, path string) answer {
		t.Helper()
		request, err := http.NewRequestWithContext(context.Background(), method, web.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = response.Body.Close() }()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return answer{response.StatusCode, response.Header, string(body)}
	}
	if ping := get(http.MethodGet, "/probe/ping"); ping.status != http.StatusNoContent || ping.header.Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("/probe/ping answered %d", ping.status)
	}
	for path, want := range map[string][]byte{"/probe/pixel.png": pixel, "/probe/picture.png": picture} {
		if got := get(http.MethodGet, path); got.status != http.StatusOK || got.header.Get("Content-Type") != "image/png" || got.body != string(want) {
			t.Errorf("%s answered %d, %s, %d bytes", path, got.status, got.header.Get("Content-Type"), len(got.body))
		}
	}
	if asked := get(http.MethodOptions, "/probe/ping"); asked.status != http.StatusNoContent || asked.header.Get("Access-Control-Allow-Private-Network") != "true" {
		t.Errorf("a browser's question answered %d", asked.status)
	}
}

func TestListedMustBeAnOrigin(t *testing.T) {
	for _, bad := range []string{"127.0.0.1:18090", "http://127.0.0.1:18090/mcp", "http://"} {
		if err := run("", bad, false, ""); err == nil || !strings.Contains(err.Error(), "is not an origin") {
			t.Errorf("-listed %q: %v", bad, err)
		}
	}
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	encoded, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

// The first line the probe writes names its version, so that a log read
// later says which release wrote it; a build from source says it has none.
func TestStartLineNamesTheVersion(t *testing.T) {
	was := version
	t.Cleanup(func() { version = was })
	version = ""
	if got, want := startLine(""), "probe-server built from source, without a version: stdio"; got != want {
		t.Errorf("from source over stdio: %q, want %q", got, want)
	}
	version = "v1.2.0"
	if got, want := startLine(""), "probe-server v1.2.0: stdio"; got != want {
		t.Errorf("over stdio: %q, want %q", got, want)
	}
	if got, want := startLine(":8080"), "probe-server v1.2.0: streamable HTTP on :8080/mcp"; got != want {
		t.Errorf("over HTTP: %q, want %q", got, want)
	}
}

// Without sessions the server gives no session id, and answers a client
// that sends no initialize and names its protocol version in each request,
// as Goose does. With sessions the SDK refuses such a request.
func TestWithoutSessionsARequestStandsAlone(t *testing.T) {
	t.Parallel()
	const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"test","version":"1"}}}}`
	for _, sessions := range []bool{false, true} {
		web := httptest.NewServer(httpHandlerLogged(listed, nil, nil, sessions))
		t.Cleanup(web.Close)
		req, err := http.NewRequest(http.MethodPost, web.URL+"/mcp", strings.NewReader(list))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", "2026-07-28")
		req.Header.Set("Mcp-Method", "tools/list")
		answer, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(answer.Body)
		_ = answer.Body.Close()
		listedTools := strings.Contains(string(body), `"probe_report"`)
		if listedTools == sessions {
			t.Errorf("sessions %v: tools listed is %v; the answer is %d %s", sessions, listedTools, answer.StatusCode, body)
		}
		if id := answer.Header.Get("Mcp-Session-Id"); !sessions && id != "" {
			t.Errorf("without sessions the answer names a session, %q", id)
		}
	}
}
