package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/record"
	"github.com/vriesdemichael/mcp-client-tests/tap"
)

// The layout inside a client's container: what run mounts, and where the
// run's logs go.
const (
	mounted    = "/opt/clienttests"
	configFile = mounted + "/clienttests.json"
	serverBin  = mounted + "/server"
	serverEnv  = mounted + "/server.env"
	outDir     = "/out"
)

// runServe starts the server under test, as a client is configured to:
// with the environment of server.env, its arguments from the config, and its
// traffic logged by the tap.
func runServe(args []string) int {
	flags := flag.NewFlagSet("serve", flag.ExitOnError)
	logPath := flags.String("log", outDir+"/tap.jsonl", "file to append the server's traffic to")
	_ = flags.Parse(args)
	file, err := os.OpenFile(*logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644) //nolint:gosec // the run's own log
	if err != nil {
		fmt.Fprintln(os.Stderr, "serve:", err)
		return 1
	}
	defer func() { _ = file.Close() }()
	// The server runs in a container of its own: pass the client to it.
	if address := relayAddress(); address != "" {
		return relayClient(address, os.Stdin, os.Stdout, relayDialFor, tap.NewLog(file), os.Getpid())
	}
	config, err := record.LoadConfig(configFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "serve:", err)
		return 1
	}
	env, err := readEnv(serverEnv)
	if err != nil && !os.IsNotExist(err) {
		fmt.Fprintln(os.Stderr, "serve:", err)
		return 1
	}
	for _, entry := range env {
		key, value, _ := strings.Cut(entry, "=")
		_ = os.Setenv(key, value)
	}
	return tap.Run(serverBin, config.Args, file)
}

// readEnv reads KEY=VALUE lines, with or without export and quotes, as
// KEY=VALUE entries.
func readEnv(path string) ([]string, error) {
	file, err := os.Open(path) //nolint:gosec // the mounted environment
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	var env []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(scanner.Text()), "export "))
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(key, "#") {
			continue
		}
		env = append(env, strings.TrimSpace(key)+"="+strings.Trim(strings.TrimSpace(value), `"'`))
	}
	return env, scanner.Err()
}

// mountedServerStarts reports why the server that run mounted into this
// container, which serve starts for each of the client's connections,
// cannot start (tap.Starts), with its arguments from the config and the
// environment of server.env, which only the server is given. It checks
// nothing where the server runs behind the relay, which checks its own.
func mountedServerStarts(configPath, binary, envPath string, limit time.Duration) error {
	if relayAddress() != "" {
		return nil
	}
	config, err := record.LoadConfig(configPath)
	if err != nil {
		return err
	}
	env, err := readEnv(envPath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	start := func() *exec.Cmd {
		server := exec.Command(binary, config.Args...) //nolint:gosec // the server under test
		server.Env = append(os.Environ(), env...)
		server.Stderr = os.Stderr
		return server
	}
	if err := startsWithin(start, limit); err != nil {
		return fmt.Errorf("the server %s did not start: %w; no scenario ran", config.Server, err)
	}
	return nil
}

// runScenarios prints the scenarios' steps for a shell driver, one a line,
// its fields divided by the unit separator, 0x1f:
//
//	<scenario>	say	<message>	<the call's question as JSON, or empty>
//	<scenario>	prompt	<the prompt's name>
//	<scenario>	press	<button>	<text of the view it is in, or empty>	<picture's name, or empty>	<open or cancel for a link, or empty>
//	<scenario>	await	<tool the view calls>	<argument the call carries>
func runScenarios(_ []string) error {
	config, err := record.LoadConfig(configFile)
	if err != nil {
		return err
	}
	for _, scenario := range config.Scenarios {
		for _, step := range scenario.Steps {
			switch {
			case step.Say != "":
				question := ""
				if step.Call != nil && step.Call.Question != nil {
					encoded, err := json.Marshal(step.Call.Question)
					if err != nil {
						return err
					}
					question = string(encoded)
				}
				fmt.Printf("%s\x1fsay\x1f%s\x1f%s\n", scenario.Name, step.Say, question)
			case step.Prompt != nil:
				fmt.Printf("%s\x1fprompt\x1f%s\n", scenario.Name, step.Prompt.Name)
			case step.Attach != nil:
				fmt.Printf("%s\x1fattach\x1f%s\n", scenario.Name, step.Attach.Resource+step.Attach.Template)
			case step.Press != nil:
				fmt.Printf("%s\x1fpress\x1f%s\x1f%s\x1f%s\x1f%s\n", scenario.Name, step.Press.Button, step.Press.ViewText, step.Press.Picture, step.Press.Link)
			case step.AwaitViewCall != nil:
				fmt.Printf("%s\x1fawait\x1f%s\x1f%s\n", scenario.Name, step.AwaitViewCall.Tool, step.AwaitViewCall.Argument)
			}
		}
	}
	return nil
}

// runNoView prints why a scenario that started at a time has no view, or
// nothing when it may have one, so that a driver does not wait for a
// view that cannot come.
func runNoView(args []string) error {
	flags := flag.NewFlagSet("no-view", flag.ExitOnError)
	path := flags.String("tap", "/out/tap.jsonl", "the tap's log")
	since := flags.String("since", "", "when the scenario started, RFC 3339")
	_ = flags.Parse(args)
	after, err := time.Parse(time.RFC3339Nano, *since)
	if err != nil {
		return fmt.Errorf("since: %w", err)
	}
	entries, err := tapEntries(*path)
	if err != nil {
		return err
	}
	if why := record.NoView(entries, after); why != "" {
		fmt.Println(why)
	}
	return nil
}

// runQuestion prints the first question that the server asked the person since
// a time, with the client's answer once it gave one, as JSON, or null. The
// drivers answer it in the client's own form.
func runQuestion(args []string) error {
	flags := flag.NewFlagSet("question", flag.ExitOnError)
	path := flags.String("tap", "/out/tap.jsonl", "the tap's log")
	since := flags.String("since", "", "only a question asked after this time, RFC 3339")
	_ = flags.Parse(args)
	after, err := time.Parse(time.RFC3339Nano, *since)
	if err != nil {
		return fmt.Errorf("since: %w", err)
	}
	entries, err := tapEntries(*path)
	if err != nil {
		return err
	}
	var first *record.Asked
	if questions := record.AskedSince(entries, after); len(questions) > 0 {
		first = &questions[0]
	}
	return json.NewEncoder(os.Stdout).Encode(first)
}

// tapEntries is the tap's log so far. Its last line may still be on its way,
// so a line that is no entry is left out.
func tapEntries(path string) ([]tap.Entry, error) {
	file, err := os.Open(path) //nolint:gosec // the run's own log
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	var entries []tap.Entry
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1<<20), 64<<20)
	for scanner.Scan() {
		var entry tap.Entry
		if json.Unmarshal(scanner.Bytes(), &entry) == nil {
			entries = append(entries, entry)
		}
	}
	return entries, scanner.Err()
}

// runOpened keeps an address that a client hands the system to open: the
// container's xdg-open (clients/open) runs it in place of a browser.
func runOpened(args []string) error {
	return appendOpened(filepath.Join(outDir, record.OpenedFile), args, time.Now())
}

func appendOpened(path string, args []string, at time.Time) error {
	if len(args) == 0 {
		return errors.New("usage: clienttests opened ADDRESS")
	}
	line, err := json.Marshal(record.Opened{Time: at.UTC(), Address: args[len(args)-1]})
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644) //nolint:gosec // the run's own log
	if err != nil {
		return err
	}
	_, err = file.Write(append(line, '\n'))
	return errors.Join(err, file.Close())
}

// runAccount keeps the driver's account: "init" names the client, "add" a
// scenario that ran, from its start until now, and "rest" every scenario of
// the config that the account does not hold yet, for a run that cannot go on.
func runAccount(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: clienttests account init|add|rest [flags]")
	}
	flags := flag.NewFlagSet("account", flag.ExitOnError)
	path := flags.String("file", outDir+"/driver.json", "the account")
	client := flags.String("client", "", "init: the client")
	version := flags.String("version", "", "init: its version")
	mode := flags.String("mode", "", "init: how it reaches the scripted model")
	noViews := flags.Bool("no-views", false, "init: the client draws no views, as a terminal does not")
	name := flags.String("name", "", "add: the scenario")
	surface := flags.String("surface", "", "add: the client's surface, such as chat or code; rest: the surfaces that did not end, with commas")
	config := flags.String("config", configFile, "rest: the server's config")
	start := flags.String("start", "", "add, rest: when it started, RFC 3339")
	status := flags.String("status", "answered", "add, rest: answered, timeout, skipped or failed")
	note := flags.String("note", "", "add, rest: what to say about it")
	_ = flags.Parse(args[1:])
	var account record.Account
	switch args[0] {
	case "init":
		account = record.Account{Client: *client, Version: *version, Mode: *mode, NoViews: *noViews, Scenarios: []record.RanScenario{}}
	case "add", "rest":
		content, err := os.ReadFile(*path) //nolint:gosec // the run's own account
		if err != nil {
			return err
		}
		if err := json.Unmarshal(content, &account); err != nil {
			return err
		}
		begun, err := time.Parse(time.RFC3339Nano, *start)
		if err != nil {
			return fmt.Errorf("start: %w", err)
		}
		one := record.RanScenario{Name: *name, Surface: *surface, Start: begun.UTC(), End: time.Now().UTC(), Status: *status, Note: *note}
		if args[0] == "add" {
			account.Scenarios = append(account.Scenarios, one)
			break
		}
		read, err := record.LoadConfig(*config)
		if err != nil {
			return err
		}
		account.Scenarios = append(account.Scenarios, notAccounted(account.Scenarios, read.Scenarios, splitList(*surface), one)...)
	default:
		return fmt.Errorf("unknown account command %q", args[0])
	}
	encoded, err := json.MarshalIndent(account, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(*path, append(encoded, '\n'), 0o644) //nolint:gosec // a report
}

// notAccounted is each scenario in each surface that the account does not
// hold, as one says it.
func notAccounted(held []record.RanScenario, scenarios []record.Scenario, surfaces []string, one record.RanScenario) []record.RanScenario {
	var rest []record.RanScenario
	for _, surface := range surfaces {
		for _, scenario := range scenarios {
			one.Name, one.Surface = scenario.Name, surface
			if !slices.ContainsFunc(held, func(r record.RanScenario) bool { return r.Name == one.Name && r.Surface == one.Surface }) {
				rest = append(rest, one)
			}
		}
	}
	return rest
}
