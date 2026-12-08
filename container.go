package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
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
	if err := loadEnv(serverEnv); err != nil && !os.IsNotExist(err) {
		fmt.Fprintln(os.Stderr, "serve:", err)
		return 1
	}
	return tap.Run(serverBin, config.Args, file)
}

// loadEnv sets KEY=VALUE lines, with or without export and quotes.
func loadEnv(path string) error {
	file, err := os.Open(path) //nolint:gosec // the mounted environment
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(scanner.Text()), "export "))
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(key, "#") {
			continue
		}
		_ = os.Setenv(strings.TrimSpace(key), strings.Trim(strings.TrimSpace(value), `"'`))
	}
	return scanner.Err()
}

// runScenarios prints the scenarios' steps for a shell driver, one a line,
// tab-separated:
//
//	<scenario>	say	<message>
//	<scenario>	press	<button>	<text of the view it is in, or empty>	<picture's name, or empty>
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
				fmt.Printf("%s\tsay\t%s\t\n", scenario.Name, step.Say)
			case step.Press != nil:
				fmt.Printf("%s\tpress\t%s\t%s\t%s\n", scenario.Name, step.Press.Button, step.Press.ViewText, step.Press.Picture)
			case step.AwaitViewCall != nil:
				fmt.Printf("%s\tawait\t%s\t%s\n", scenario.Name, step.AwaitViewCall.Tool, step.AwaitViewCall.Argument)
			}
		}
	}
	return nil
}

// runAccount keeps the driver's account: "init" names the client, "add" a
// scenario that ran, from its start until now.
func runAccount(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: clienttests account init|add [flags]")
	}
	flags := flag.NewFlagSet("account", flag.ExitOnError)
	path := flags.String("file", outDir+"/driver.json", "the account")
	client := flags.String("client", "", "init: the client")
	version := flags.String("version", "", "init: its version")
	mode := flags.String("mode", "", "init: how it reaches the scripted model")
	name := flags.String("name", "", "add: the scenario")
	surface := flags.String("surface", "", "add: the client's surface, such as chat or code")
	start := flags.String("start", "", "add: when it started, RFC 3339")
	status := flags.String("status", "answered", "add: answered, timeout, skipped or failed")
	note := flags.String("note", "", "add: what to say about it")
	_ = flags.Parse(args[1:])
	var account record.Account
	switch args[0] {
	case "init":
		account = record.Account{Client: *client, Version: *version, Mode: *mode, Scenarios: []record.RanScenario{}}
	case "add":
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
		account.Scenarios = append(account.Scenarios, record.RanScenario{Name: *name, Surface: *surface, Start: begun.UTC(), End: time.Now().UTC(), Status: *status, Note: *note})
	default:
		return fmt.Errorf("unknown account command %q", args[0])
	}
	encoded, err := json.MarshalIndent(account, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(*path, append(encoded, '\n'), 0o644) //nolint:gosec // a report
}
