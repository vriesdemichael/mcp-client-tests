// Command probe-server is the harness's probe: a server whose view measures
// what its host lets a view do, and hands that report to the server in the
// documented host-report shape (docs/agents/records.md, "The host-report
// shape"). The harness's CI runs it in every client, so every host row that
// a view can measure without a person has a value in every client surface.
// A second view, the showcase, measures nothing: it shows what its host lets
// a view draw and offer, as an app would, for a picture of each client.
//
// It offers two tools to the model, which open the views, and four to the
// views:
//
//   - probe, the model's tool, whose result the probe's page draws;
//   - probe_wide, the model's tool, whose view is too wide on purpose;
//   - probe_showcase, the model's tool, whose result the showcase draws;
//   - probe_report, which takes the page's report (app only);
//   - probe_echo, which answers with what it was given (app only);
//   - probe_meta, which answers with a _meta of a given size (app only);
//   - probe_model_only, a tool for the model alone, which the page calls to
//     see whether the host refuses it.
//
// The page reads three resources: itself, a picture and a text. The
// showcase reads a fourth, a picture it draws. Over HTTP the server also
// answers the page's fetch and picture at /probe/ping and /probe/pixel.png,
// and the showcase's picture at /probe/picture.png, the address the pages
// declare in their policy.
//
//	probe-server                                        (stdio)
//	probe-server -http :8080 -listed http://127.0.0.1:18090
//	                                                    (streamable HTTP at http://<host>:8080/mcp)
//
// Over HTTP it logs every request to stderr, a JSON object a line
// (requestlog.go); -quiet turns that off.
package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// pageURI is the probe's page, which probe names in its _meta.
	pageURI = "ui://probe/page.html"
	// pictureURI and textURI are the resources the page reads besides
	// itself.
	pictureURI = "ui://probe/fixture.png"
	textURI    = "ui://probe/fixture.txt"
	// showcaseURI is the showcase's page, which probe_showcase names, and
	// showcasePictureURI the picture it reads through the host.
	showcaseURI        = "ui://probe/showcase.html"
	showcasePictureURI = "ui://probe/picture.png"
	// wideURI is the page that is too wide on purpose, which probe_wide
	// names.
	wideURI = "ui://probe/wide.html"
	// noteURI is a resource for a person to attach to a message, and
	// noteTemplate a template whose variables the server completes.
	noteURI      = "probe://welcome"
	noteTemplate = "probe://topics/{topic}/notes/{note}"
	// viewMIMEType marks a page as an MCP Apps view.
	viewMIMEType = "text/html;profile=mcp-app"
	// metaKey is where a result carries what the page looks for in _meta.
	metaKey = "mcp-client-tests/probe"
	// fixtureText is the text resource, which the page compares with what
	// it reads.
	fixtureText = "mcp-client-tests probe fixture\n"
	// mostMetaKiB is the largest _meta probe_meta answers with. The page
	// tries no more than this: Codex ends the server's connection for the
	// whole conversation on a call that carries 16 MiB.
	mostMetaKiB = 4096
	// settingsMark is where the page takes its settings, which the server
	// writes in when it serves the page.
	settingsMark = "/*PROBE_SETTINGS*/{}"
)

// page is the probe's view: it measures its host and reports with
// probe_report.
//
//go:embed page.html
var page string

// showcase is the probe's second view, which shows what its host lets a
// view draw and offer, as an app would, and measures nothing.
//
//go:embed showcase.html
var showcase string

// wide is a view that is wider than any client shows, on purpose.
//
//go:embed wide.html
var wide string

// pixelPNG is a picture of one pixel, in base64: the picture resource, and
// the picture the page loads from the listed address.
const pixelPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

var pixel, _ = base64.StdEncoding.DecodeString(pixelPNG)

// Settings are what the page is told when it is served.
type Settings struct {
	// Build tells this page apart from another build of the server: the
	// page compares it with the build a result carries.
	Build string `json:"build"`
	// Listed is the origin the page declares in its policy and fetches
	// from, which reaches this server's HTTP handler. Empty for none.
	Listed string `json:"listed"`
	// Asked is the page's own _meta.ui, which the report keeps beside what
	// the host approved.
	Asked map[string]any `json:"asked"`
	// PictureSize and Text are what the page's reads of the picture and the
	// text must give.
	PictureSize int    `json:"picture_size"`
	Text        string `json:"text"`
}

// ShowcaseSettings are what the showcase is told when it is served.
type ShowcaseSettings struct {
	// Listed is the origin it declares and draws a picture from; empty for
	// none.
	Listed string `json:"listed"`
	// Picture is the picture as a data: address, its first source.
	Picture string `json:"picture"`
}

// WideOutput is probe_wide's structuredContent.
type WideOutput struct {
	Width int `json:"width"`
}

// ShowcaseOutput is probe_showcase's structuredContent, which the showcase
// shows as an app shows what its tool found.
type ShowcaseOutput struct {
	Label   string `json:"label"`
	Summary string `json:"summary"`
}

// ProbeInput is what probe takes.
type ProbeInput struct {
	Label string `json:"label,omitempty" jsonschema:"a word that tells this run apart; the view checks that it arrives as the tool's input"`
}

// ProbeOutput is probe's structuredContent.
type ProbeOutput struct {
	// Arguments are the arguments the server was called with, which the page
	// compares with the tool input the host gave it.
	Arguments ProbeInput `json:"arguments"`
	// Build is the server's build, which the page compares with its own.
	Build string `json:"build"`
}

// ReportInput is what probe_report takes.
type ReportInput struct {
	Report map[string]any `json:"report" jsonschema:"the page's report of its host, in the host-report shape"`
}

// ReportOutput is probe_report's structuredContent.
type ReportOutput struct {
	Received bool `json:"received"`
	// Checks is how many checks the report holds.
	Checks int `json:"checks"`
}

// EchoInput is what probe_echo takes, and EchoOutput what it gives.
type EchoInput struct {
	Token string `json:"token" jsonschema:"any text; the answer gives it back"`
}

// EchoOutput is probe_echo's structuredContent.
type EchoOutput struct {
	Echo string `json:"echo"`
}

// MetaInput is what probe_meta takes.
type MetaInput struct {
	KiB int `json:"kib" jsonschema:"how many KiB of filler the answer's _meta carries, at most 4096"`
}

// MetaOutput is probe_meta's structuredContent.
type MetaOutput struct {
	KiB int `json:"kib"`
}

// ReachedOutput is probe_model_only's structuredContent.
type ReachedOutput struct {
	Reached bool `json:"reached"`
}

// version is the release the probe was published as, such as v1.2.0. The
// image's build sets it (Dockerfile), and so does the build of a bundle
// (the harness's release bundle); a build from the source leaves it empty.
var version string

// startLine is the first line the probe writes to stderr: its version, and
// what it serves. A log read later then says which release wrote it.
func startLine(addr string) string {
	named := version
	if named == "" {
		named = "built from source, without a version"
	}
	if addr == "" {
		return fmt.Sprintf("probe-server %s: stdio", named)
	}
	return fmt.Sprintf("probe-server %s: streamable HTTP on %s/mcp", named, addr)
}

func main() {
	addr := flag.String("http", "", "serve streamable HTTP on this address, such as :8080, instead of stdio")
	listed := flag.String("listed", "", "the origin at which the client reaches this server's HTTP handler, such as http://127.0.0.1:18090; the page declares it in its policy and fetches from it")
	guided := flag.Bool("guided", false, "serve the client check, the guided view for a person, as a hosted server does")
	reports := flag.String("reports", "", "with -guided, the folder the client check's reports go to, one file per run")
	quiet := flag.Bool("quiet", false, "with -http, write no request log: nothing but the line that says the server started")
	logBodies := flag.Bool("log-bodies", false, "with -http, also log every JSON-RPC body in full, the requests and the answers; this exposes tool arguments and results, resource contents and whatever else a client sends, so use it only on a server of your own that no one else reaches")
	noSessions := flag.Bool("no-sessions", false, "with -http, give no session ids: each request stands alone, as in MCP's stateless protocol, which a client that sends no initialize needs")
	flag.Parse()
	if err := serve(*addr, *listed, *guided, *reports, requestLogFor(*addr, *quiet, *logBodies, os.Stderr), !*noSessions); err != nil {
		log.Fatal(err)
	}
}

// run is serve without a request log.
func run(addr, listed string, guided bool, reports string) error {
	return serve(addr, listed, guided, reports, nil, true)
}

// serve runs the server: over stdio, or over HTTP at addr, where requests
// is the log of what every client did, or nil for none, and sessions says
// whether it gives session ids. Over stdio it logs
// no request, whatever requests is.
func serve(addr, listed string, guided bool, reports string, requests *requestLog, sessions bool) error {
	if listed != "" {
		parsed, err := url.Parse(listed)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" || (parsed.Path != "" && parsed.Path != "/") {
			return fmt.Errorf("-listed %q is not an origin such as http://127.0.0.1:18090", listed)
		}
		listed = parsed.Scheme + "://" + parsed.Host
	}
	var checks *checkStore
	if guided {
		if reports == "" {
			return errNoReports
		}
		var err error
		if checks, err = newCheckStore(reports); err != nil {
			return err
		}
	}
	fmt.Fprintln(os.Stderr, startLine(addr))
	if addr == "" {
		return newServerWith(listed, checks).Run(context.Background(), &mcp.StdioTransport{})
	}
	requests.started(addr, listed, guided)
	server := &http.Server{Addr: addr, Handler: httpHandlerLogged(listed, checks, requests, sessions), ReadHeaderTimeout: 10 * time.Second}
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// httpHandler serves the server over streamable HTTP at /mcp, the page's
// fetch and picture at /probe/ping and /probe/pixel.png, and the showcase's
// picture at /probe/picture.png.
func httpHandler(listed string) http.Handler {
	return httpHandlerWith(listed, nil)
}

// httpHandlerWith is httpHandler, and with a store of the client check's
// reports also the check, and /probe/report, where its page posts a report
// that the host did not pass on.
func httpHandlerWith(listed string, checks *checkStore) http.Handler {
	return httpHandlerLogged(listed, checks, nil, true)
}

// httpHandlerLogged is httpHandlerWith, and with a request log it logs
// every request, the ones that no address here answers too (requestlog.go).
// Without sessions the server gives no session ids and each request stands
// alone. The SDK's server with sessions refuses a request that names its
// protocol version in _meta, which is how a client that sends no initialize
// speaks (Goose 1.64.0); without sessions it answers it.
func httpHandlerLogged(listed string, checks *checkStore, requests *requestLog, sessions bool) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return newServerLogged(listed, checks, requests)
	}, &mcp.StreamableHTTPOptions{Stateless: !sessions, Logger: requests.sdkLogger(), MaxRequestBodyBytes: mostBody}))
	if checks != nil {
		mux.HandleFunc("/probe/report", checks.handleReport)
		mux.HandleFunc("/results", checks.handleResults)
		mux.HandleFunc("/results.json", checks.handleResults)
	}
	mux.HandleFunc("/probe/ping", func(w http.ResponseWriter, r *http.Request) {
		if preflight(w, r) {
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	for path, content := range map[string][]byte{"/probe/pixel.png": pixel, "/probe/picture.png": picture} {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if preflight(w, r) {
				return
			}
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(content)
		})
	}
	return requests.wrap(mux)
}

// preflight lets any page reach the two addresses, including one that a
// browser asks first because the page is public and the address is on the
// machine (Private Network Access), and answers such a question.
func preflight(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if r.Method != http.MethodOptions {
		return false
	}
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Set("Access-Control-Allow-Private-Network", "true")
	w.WriteHeader(http.StatusNoContent)
	return true
}

// build is the page's build: a hash of the page, so that a host that kept
// an older page shows as one.
func build() string {
	sum := sha256.Sum256([]byte(page))
	return hex.EncodeToString(sum[:6])
}

// uiMeta is the page's _meta.ui: the clipboard, which a press writes, and
// the policy it asks for, which lets it reach the listed origin and nothing
// else.
func uiMeta(listed string) map[string]any {
	ui := map[string]any{"permissions": map[string]any{"clipboardWrite": map[string]any{}}}
	if listed != "" {
		ui["csp"] = map[string]any{
			"connectDomains":  []string{listed},
			"resourceDomains": []string{listed},
		}
	}
	return ui
}

// pageText is the page with its settings written in.
func pageText(listed string) string {
	settings, _ := json.Marshal(Settings{ //nolint:errchkjson // plain values
		Build:       build(),
		Listed:      listed,
		Asked:       uiMeta(listed),
		PictureSize: len(pixel),
		Text:        fixtureText,
	})
	return strings.Replace(page, settingsMark, string(settings), 1)
}

// showcaseMeta is the showcase's _meta.ui: the policy it asks for, which
// lets it draw pictures from the listed origin and from nowhere else.
func showcaseMeta(listed string) map[string]any {
	if listed == "" {
		return map[string]any{}
	}
	return map[string]any{"csp": map[string]any{"resourceDomains": []string{listed}}}
}

// showcaseText is the showcase with its settings written in.
func showcaseText(listed string) string {
	settings, _ := json.Marshal(ShowcaseSettings{Listed: listed, Picture: pictureData}) //nolint:errchkjson // plain values
	return strings.Replace(showcase, settingsMark, string(settings), 1)
}

// newServer is the server with its tools, its pages and the pages'
// resources.
func newServer(listed string) *mcp.Server {
	return newServerWith(listed, nil)
}

// newServerWith is newServer, and with a store of the client check's
// reports also the client check (guided.go).
func newServerWith(listed string, checks *checkStore) *mcp.Server {
	return newServerLogged(listed, checks, nil)
}

// newServerLogged is newServerWith, and with a request log the server tells
// the log what it answered and what it sent.
func newServerLogged(listed string, checks *checkStore, requests *requestLog) *mcp.Server {
	options := &mcp.ServerOptions{CompletionHandler: complete}
	if requests != nil {
		options.Logger = requests.sdkLogger()
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "probe", Version: "1.0.0"}, options)
	requests.observe(server)
	appOnly := func() mcp.Meta {
		return mcp.Meta{"ui": map[string]any{"resourceUri": pageURI, "visibility": []string{"app"}}}
	}

	mcp.AddTool(server, &mcp.Tool{
		Name:        "probe",
		Description: "Open the probe's view, which measures what this client lets an MCP Apps view do.",
		Meta:        mcp.Meta{"ui": map[string]any{"resourceUri": pageURI}},
	}, func(_ context.Context, _ *mcp.CallToolRequest, in ProbeInput) (*mcp.CallToolResult, ProbeOutput, error) {
		out := ProbeOutput{Arguments: in, Build: build()}
		result := text("The probe's view measures what this client lets a view do, and hands its report to probe_report.")
		result.Meta = mcp.Meta{metaKey: map[string]any{"build": out.Build}}
		return result, out, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "probe_report",
		Description: "Take the probe view's report of its host. The view calls it; the model need not.",
		Meta:        appOnly(),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in ReportInput) (*mcp.CallToolResult, ReportOutput, error) {
		checks, _ := in.Report["checks"].(map[string]any)
		out := ReportOutput{Received: true, Checks: len(checks)}
		return text(fmt.Sprintf("Received a report of %d checks.", out.Checks)), out, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "probe_echo",
		Description: "Give back the token. The probe's view calls it to see that its tool calls reach the server.",
		Meta:        appOnly(),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in EchoInput) (*mcp.CallToolResult, EchoOutput, error) {
		return text(in.Token), EchoOutput{Echo: in.Token}, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "probe_meta",
		Description: "Answer with a _meta of the given size. The probe's view calls it to find the largest _meta that reaches it.",
		Meta:        appOnly(),
	}, func(_ context.Context, _ *mcp.CallToolRequest, in MetaInput) (*mcp.CallToolResult, MetaOutput, error) {
		if in.KiB < 1 || in.KiB > mostMetaKiB {
			return nil, MetaOutput{}, fmt.Errorf("kib must be between 1 and %d", mostMetaKiB)
		}
		result := text(fmt.Sprintf("A _meta of %d KiB.", in.KiB))
		result.Meta = mcp.Meta{metaKey: map[string]any{"kib": in.KiB, "filler": strings.Repeat("x", in.KiB<<10)}}
		return result, MetaOutput(in), nil
	})

	// probe_model_only is the model's alone: visibility "model" tells a host
	// to refuse it to a view, and the page calls it to see whether it does. It
	// draws no view, so the press scenarios end with it: the driver types it,
	// and finds a message a view left in the message box.
	mcp.AddTool(server, &mcp.Tool{
		Name:        "probe_model_only",
		Description: "Answer that this tool was reached. It is for the model alone; the probe's view calls it to see whether the client refuses it.",
		Meta:        mcp.Meta{"ui": map[string]any{"visibility": []string{"model"}}},
	}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, ReachedOutput, error) {
		return text("Reached."), ReachedOutput{Reached: true}, nil
	})

	// probe_wide opens a view wider than any client shows, so that a run sees
	// how each client treats one, and that the record says it does not fit.
	mcp.AddTool(server, &mcp.Tool{
		Name:        "probe_wide",
		Description: "Open a view that is too wide on purpose, to see what this client does with one.",
		Meta:        mcp.Meta{"ui": map[string]any{"resourceUri": wideURI}},
	}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, WideOutput, error) {
		return text("The view is 3000 px wide on purpose."), WideOutput{Width: 3000}, nil
	})

	// probe_showcase opens the showcase, which shows the label it is given
	// and the summary it answers with, as an app shows what its tool found.
	mcp.AddTool(server, &mcp.Tool{
		Name:        "probe_showcase",
		Description: "Open the probe's showcase, a small view that shows what this client lets a view draw and offer.",
		Meta:        mcp.Meta{"ui": map[string]any{"resourceUri": showcaseURI}},
	}, func(_ context.Context, _ *mcp.CallToolRequest, in ProbeInput) (*mcp.CallToolResult, ShowcaseOutput, error) {
		out := ShowcaseOutput{Label: in.Label, Summary: "four pictures, five buttons and a line from the server."}
		return text("The probe's showcase shows what this client lets a view draw and offer."), out, nil
	})

	ui := uiMeta(listed)
	server.AddResource(&mcp.Resource{
		URI:         pageURI,
		Name:        "probe-page",
		Title:       "The probe's view",
		Description: "The page that measures what its host lets a view do.",
		MIMEType:    viewMIMEType,
		Meta:        mcp.Meta{"ui": ui},
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
			URI:      req.Params.URI,
			MIMEType: viewMIMEType,
			Text:     pageText(listed),
			Meta:     mcp.Meta{"ui": ui},
		}}}, nil
	})
	server.AddResource(&mcp.Resource{
		URI:         pictureURI,
		Name:        "probe-picture",
		Description: "A picture of one pixel, which the probe's view reads.",
		MIMEType:    "image/png",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, MIMEType: "image/png", Blob: pixel}}}, nil
	})
	server.AddResource(&mcp.Resource{
		URI:         textURI,
		Name:        "probe-text",
		Description: "A line of text, which the probe's view reads.",
		MIMEType:    "text/plain",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, MIMEType: "text/plain", Text: fixtureText}}}, nil
	})
	addNotes(server)
	// A prompt, so that the record can say whether a client asks for a
	// server's prompts, and runs one with what the person gives.
	server.AddPrompt(&mcp.Prompt{
		Name:        "probe_prompt",
		Title:       "Measure this app",
		Description: "Ask for the probe's view, as a person would.",
		Arguments: []*mcp.PromptArgument{
			{Name: "label", Description: "a word that the view shows, to tell this run from another"},
			{Name: "focus", Description: "what to look at first, such as links"},
		},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		return &mcp.GetPromptResult{Messages: []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: promptText(req.Params.Arguments)}}}}, nil
	})
	server.AddResource(&mcp.Resource{
		URI:         wideURI,
		Name:        "probe-wide",
		Title:       "The probe's view that is too wide",
		Description: "A page that is 3000 px wide on purpose.",
		MIMEType:    viewMIMEType,
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, MIMEType: viewMIMEType, Text: wide}}}, nil
	})
	shown := showcaseMeta(listed)
	server.AddResource(&mcp.Resource{
		URI:         showcaseURI,
		Name:        "probe-showcase",
		Title:       "The probe's showcase",
		Description: "The page that shows what its host lets a view draw and offer.",
		MIMEType:    viewMIMEType,
		Meta:        mcp.Meta{"ui": shown},
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
			URI:      req.Params.URI,
			MIMEType: viewMIMEType,
			Text:     showcaseText(listed),
			Meta:     mcp.Meta{"ui": shown},
		}}}, nil
	})
	server.AddResource(&mcp.Resource{
		URI:         showcasePictureURI,
		Name:        "probe-showcase-picture",
		Description: "A small landscape, which the showcase reads and draws.",
		MIMEType:    "image/png",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, MIMEType: "image/png", Blob: picture}}}, nil
	})
	if checks != nil {
		addGuided(server, listed, checks)
	}
	return server
}

// promptText is what the prompt gives the model for the person's arguments.
func promptText(given map[string]string) string {
	said := "Open the probe's view, and say what this app lets a view do."
	if label := given["label"]; label != "" {
		said += fmt.Sprintf(" Give the view the label %q.", label)
	}
	if focus := given["focus"]; focus != "" {
		said += fmt.Sprintf(" Look at this first: %s.", focus)
	}
	return said
}

// text is a result whose content is one text block. The SDK adds the
// handler's output as structuredContent.
func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}
