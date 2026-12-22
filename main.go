// Command clienttests runs an MCP server's views in real AI clients, each in
// a Linux container, with a scripted model in place of inference, and writes
// what it measured as records and a compatibility matrix.
//
//	clienttests verify [-accept] -expected E D... (the records against the expected results)
//	clienttests images -expected E D...         (each client surface's view image, for a run as expected; see verify.go)
//	clienttests record -config C -run D          (records.json from a run's logs)
//	clienttests matrix -out M.md D...            (the matrix of every records.json found)
//	clienttests report -expected E -out R.html D... (one HTML page: verdicts, screenshots, checks)
//	clienttests run    -config C -client CLIENT -server-binary B [-env E] [-out D]
//	clienttests release check|notes|compose|bundle (a release's note, text, Compose file and the probe's bundles; see release.go)
//	clienttests drift move|report                (the drift check: each client's newest release tried; see drift.go)
//	clienttests compat -folder F -out D          (the docs site's compatibility pages, from the probe's results; see compat.go)
//
// and, inside the containers of a Compose run (compose.yaml):
//
//	clienttests client CLIENT                    (fetch the client, drive it, judge the run)
//	clienttests fetch [-drive|-depends] CLIENT   (the client from its vendor, checked, into the cache)
//	clienttests host -mcp M -listen A            (the relay in the server's container: the mcp.json entry's server per connection)
//
// and the drivers' helpers:
//
//	clienttests model -addr A -server S -log L   (the scripted model, every wire)
//	clienttests tap -log L -- server args...     (the server, its traffic logged)
//	clienttests wait -log L -done N -timeout T   (until the model has ended N turns)
//	clienttests wait -quiet D | -method M        (until the server's traffic pauses for D; until it answers M)
//	clienttests serve                            (the server under test, under the tap, as the config says; or the client's end of the relay)
//	clienttests scenarios                        (the scenarios' messages, one a line, for shell drivers)
//	clienttests account init|add|rest ...        (the driver's account of what ran when)
//	clienttests opened ADDRESS                   (what a client opens outside its window, in place of the system's opener)
//
// It imports nothing of the server it tests: a repository gives it a config
// (clienttests.json) with the server's name, how to start it, and the
// scenarios, so the same harness serves bb and mm-mcp.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/record"
	"github.com/vriesdemichael/mcp-client-tests/scripted"
	"github.com/vriesdemichael/mcp-client-tests/tap"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: clienttests check|client|fetch|host|serve|verify|stability|matrix|report|pins|drift|compat|images|release|run|record|model|tap|wait|scenarios|account|opened ...")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "model":
		err = runModel(os.Args[2:])
	case "tap":
		os.Exit(runTap(os.Args[2:]))
	case "wait":
		err = runWait(os.Args[2:])
	case "record":
		err = runRecord(os.Args[2:])
	case "matrix":
		err = runMatrix(os.Args[2:])
	case "report":
		err = runReport(os.Args[2:])
	case "serve":
		os.Exit(runServe(os.Args[2:]))
	case "host":
		os.Exit(runHost(os.Args[2:]))
	case "scenarios":
		err = runScenarios(os.Args[2:])
	case "check":
		err = runCheck(os.Args[2:])
	case "question":
		err = runQuestion(os.Args[2:])
	case "no-view":
		err = runNoView(os.Args[2:])
	case "opened":
		err = runOpened(os.Args[2:])
	case "account":
		err = runAccount(os.Args[2:])
	case "run":
		err = runClient(os.Args[2:])
	case "pins":
		err = runPins(os.Args[2:])
	case "drift":
		err = runDrift(os.Args[2:])
	case "compat":
		err = runCompat(os.Args[2:])
	case "images":
		err = runImages(os.Args[2:])
	case "release":
		err = runRelease(os.Args[2:])
	case "verify":
		err = runVerify(os.Args[2:])
	case "stability":
		err = runStability(os.Args[2:])
	case "client":
		os.Exit(runClientService(os.Args[2:]))
	case "fetch":
		err = runFetch(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "clienttests:", err)
		os.Exit(1)
	}
}

func runModel(args []string) error {
	flags := flag.NewFlagSet("model", flag.ExitOnError)
	addr := flags.String("addr", "127.0.0.1:18080", "address to listen on")
	server := flags.String("server", "", "the name the client was given for the MCP server")
	logPath := flags.String("log", "", "file to append every request to, as JSON lines")
	configPath := flags.String("config", "", "the config whose scenarios give messages, answers and titles in a person's words")
	_ = flags.Parse(args)
	model := &scripted.Model{Server: *server}
	if *configPath != "" {
		config, err := record.LoadConfig(*configPath)
		if err != nil {
			return err
		}
		model.Lines = config.Lines()
	}
	if *logPath != "" {
		file, err := os.OpenFile(*logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644) //nolint:gosec // the run's own log
		if err != nil {
			return err
		}
		defer func() { _ = file.Close() }()
		model.Log = file
	}
	fmt.Fprintln(os.Stderr, "scripted model on http://"+*addr)
	return (&http.Server{Addr: *addr, Handler: model.Handler(), ReadHeaderTimeout: 10 * time.Second}).ListenAndServe()
}

func runTap(args []string) int {
	flags := flag.NewFlagSet("tap", flag.ExitOnError)
	logPath := flags.String("log", "", "file to append every message to, as JSON lines")
	_ = flags.Parse(args)
	rest := flags.Args()
	if len(rest) == 0 || *logPath == "" {
		fmt.Fprintln(os.Stderr, "usage: clienttests tap -log L -- server args...")
		return 2
	}
	file, err := os.OpenFile(*logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644) //nolint:gosec // the run's own log
	if err != nil {
		fmt.Fprintln(os.Stderr, "tap:", err)
		return 1
	}
	defer func() { _ = file.Close() }()
	return tap.Run(rest[0], rest[1:], file)
}

// runWait waits until the model has ended done turns (scripted.Answer.Ends),
// for drivers that cannot read the page.
func runWait(args []string) error {
	flags := flag.NewFlagSet("wait", flag.ExitOnError)
	logPath := flags.String("log", "", "the scripted model's log")
	done := flags.Int("done", 1, "how many turns the model ended to wait for: results answered with Done, or scripts whose tool is not offered")
	timeout := flags.Duration("timeout", 90*time.Second, "how long to wait")
	tapLog := flags.String("tap", "/out/tap.jsonl", "the tap's log")
	call := flags.String("view-call", "", "wait instead for a tools/call of this tool in the tap's log")
	argument := flags.String("argument", "", "with -view-call: the argument the call must carry")
	settle := flags.Duration("settle", time.Second, "with -view-call: then until the tap's log has not grown for this long, the view's other calls done")
	since := flags.String("since", "", "with -view-call or -method: only after this time, RFC 3339")
	quiet := flags.Duration("quiet", 0, "wait instead until the tap's log has not grown for this long")
	method := flags.String("method", "", "wait instead until the server answered a request of this method")
	requests := flags.Int("requests", -1, "wait instead until the model's log holds this many requests, and print how many it holds; 0 prints it at once")
	serverTools := flags.String("server-tools", "", "print instead how many tools of this server the model's newest request offered or named as held back, and return")
	_ = flags.Parse(args)
	if *serverTools != "" {
		fmt.Println(serverToolsInNewestRequest(*logPath, *serverTools))
		return nil
	}
	deadline := time.Now().Add(*timeout)
	after, _ := time.Parse(time.RFC3339Nano, *since)
	if *quiet > 0 {
		return waitQuiet(*tapLog, *quiet, deadline, *timeout)
	}
	if *requests >= 0 {
		for {
			if n := countRequests(*logPath); n >= *requests {
				fmt.Println(n)
				return nil
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("timed out after %s waiting for %d requests to the model (have %d)", *timeout, *requests, countRequests(*logPath))
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	if *method != "" {
		for !answered(*tapLog, *method, after) {
			if time.Now().After(deadline) {
				return fmt.Errorf("timed out after %s waiting for the server to answer %s", *timeout, *method)
			}
			time.Sleep(200 * time.Millisecond)
		}
		return nil
	}
	if *call != "" {
		for !sawCall(*tapLog, *call, *argument, after) {
			if time.Now().After(deadline) {
				with := ""
				if *argument != "" {
					with = " with " + *argument
				}
				return fmt.Errorf("the view never called %s%s within %s", *call, with, *timeout)
			}
			time.Sleep(500 * time.Millisecond)
		}
		// A view's call is often one of several, such as a report before
		// the measurements that follow it: a press made before they end can
		// be lost. Once the server's traffic pauses, the view has done.
		if *settle > 0 {
			if err := waitQuiet(*tapLog, *settle, deadline, *timeout); err != nil {
				return fmt.Errorf("the view called %s, but %w", *call, err)
			}
		}
		return nil
	}
	for {
		if n := countDone(*logPath); n >= *done {
			fmt.Println(n)
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out after %s waiting for the model to end %d turns (it ended %d)", *timeout, *done, countDone(*logPath))
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// countRequests is how many requests the scripted model's log holds.
func countRequests(path string) int {
	file, err := os.Open(path) //nolint:gosec // the run's own log
	if err != nil {
		return 0
	}
	defer func() { _ = file.Close() }()
	n := 0
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1<<20), 64<<20)
	for scanner.Scan() {
		var r scripted.Request
		if json.Unmarshal(scanner.Bytes(), &r) == nil {
			n++
		}
	}
	return n
}

// serverToolsInNewestRequest is how many tools of the server the model's
// newest request offered, or named as held back behind a search: a tool
// whose name has what a client puts before a server's tools (scripted.Bare).
// A driver asks before a scenario, because a client that has not started the
// server yet gives the model none of them.
func serverToolsInNewestRequest(path, server string) int {
	file, err := os.Open(path) //nolint:gosec // the run's own log
	if err != nil {
		return 0
	}
	defer func() { _ = file.Close() }()
	var newest scripted.Request
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1<<20), 64<<20)
	for scanner.Scan() {
		var r scripted.Request
		if json.Unmarshal(scanner.Bytes(), &r) == nil {
			newest = r
		}
	}
	n := 0
	for _, name := range append(append([]string{}, newest.Tools...), newest.Deferred...) {
		if scripted.Bare(server, name) != name {
			n++
		}
	}
	return n
}

func countDone(path string) int {
	file, err := os.Open(path) //nolint:gosec // the run's own log
	if err != nil {
		return 0
	}
	defer func() { _ = file.Close() }()
	n := 0
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1<<20), 64<<20)
	for scanner.Scan() {
		var r scripted.Request
		if json.Unmarshal(scanner.Bytes(), &r) == nil && r.EndsTurn {
			n++
		}
	}
	return n
}

// sawCall reports whether the tap logged the client calling tool, with
// argument when given, after since.
func sawCall(path, tool, argument string, since time.Time) bool {
	file, err := os.Open(path) //nolint:gosec // the run's own log
	if err != nil {
		return false
	}
	defer func() { _ = file.Close() }()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1<<20), 64<<20)
	for scanner.Scan() {
		var entry tap.Entry
		if json.Unmarshal(scanner.Bytes(), &entry) != nil || entry.From != "client" || entry.Time.Before(since) {
			continue
		}
		var message struct {
			Method string `json:"method"`
			Params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			} `json:"params"`
		}
		if json.Unmarshal(entry.Message, &message) != nil || message.Method != "tools/call" || message.Params.Name != tool {
			continue
		}
		if _, ok := message.Params.Arguments[argument]; argument == "" || ok {
			return true
		}
	}
	return false
}

// waitQuiet returns once the tap's log has not grown for quiet: the server's
// traffic has paused, so a view's own calls after a step are in the log. A
// log that keeps growing past the deadline is an error.
func waitQuiet(path string, quiet time.Duration, deadline time.Time, timeout time.Duration) error {
	size, changed := int64(-1), time.Now()
	for {
		now := time.Now()
		if info, err := os.Stat(path); err == nil && info.Size() != size {
			size, changed = info.Size(), now
		}
		if now.Sub(changed) >= quiet {
			return nil
		}
		if now.After(deadline) {
			return fmt.Errorf("the server's traffic did not pause for %s within %s", quiet, timeout)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// answered reports whether the tap logged the server answering a request of
// method made after since: the answer to the same id in the same scope, a
// server process or an MCP session, since each counts its ids anew.
func answered(path, method string, since time.Time) bool {
	file, err := os.Open(path) //nolint:gosec // the run's own log
	if err != nil {
		return false
	}
	defer func() { _ = file.Close() }()
	type key struct {
		scope string
		id    string
	}
	asked := map[key]bool{}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1<<20), 64<<20)
	for scanner.Scan() {
		var entry tap.Entry
		if json.Unmarshal(scanner.Bytes(), &entry) != nil || entry.Time.Before(since) {
			continue
		}
		var message struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if json.Unmarshal(entry.Message, &message) != nil || len(message.ID) == 0 {
			continue
		}
		at := key{entry.Scope(), string(message.ID)}
		switch {
		case entry.From == "client" && message.Method == method:
			asked[at] = true
		case entry.From == "server" && message.Method == "" && asked[at]:
			return true
		}
	}
	return false
}

func runRecord(args []string) error {
	flags := flag.NewFlagSet("record", flag.ExitOnError)
	configPath := flags.String("config", "clienttests.json", "the server's config")
	dir := flags.String("run", "", "the run's folder")
	_ = flags.Parse(args)
	config, err := record.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	run, err := record.LoadRun(*dir)
	if err != nil {
		return err
	}
	records := record.Records(config, run)
	if len(records) == 0 {
		return errors.New("the run holds no scenario")
	}
	encoded, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(*dir, "records.json"), append(encoded, '\n'), 0o644) //nolint:gosec // a report
}

func runMatrix(args []string) error {
	flags := flag.NewFlagSet("matrix", flag.ExitOnError)
	out := flags.String("out", "", "file to write the Markdown to; stdout when empty")
	_ = flags.Parse(args)
	var records []record.Record
	for _, root := range flags.Args() {
		err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() || entry.Name() != "records.json" {
				return err
			}
			content, err := os.ReadFile(path) //nolint:gosec // reports the harness wrote
			if err != nil {
				return err
			}
			var found []record.Record
			if err := json.Unmarshal(content, &found); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			records = append(records, found...)
			return nil
		})
		if err != nil {
			return err
		}
	}
	if len(records) == 0 {
		return errors.New("no records.json found")
	}
	matrix := "# MCP Apps views in real clients\n\nGenerated by `clienttests matrix` from measured runs; nothing here is written by hand.\n\n" + record.Matrix(records)
	if *out == "" {
		fmt.Print(matrix)
		return nil
	}
	return os.WriteFile(*out, []byte(matrix), 0o644) //nolint:gosec // a report
}
