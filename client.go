package main

// A client's container in a Compose run (ADR-004). `clienttests client
// CLIENT` fetches the client from its vendor (ADR-002), writes the config its
// driver reads and the relay's address (ADR-003), drives the client, and
// judges what the run measured against the consumer's expected results
// (ADR-005). Its exit code is the verdict, so the project's exit code is too.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/record"
)

const (
	// consumerDir is the consumer's folder in a client's container: its
	// clienttests.json and its expected results.
	consumerDir = "/consumer"
	// haveEnv lists what the run provides that scenarios may need, as -have
	// does for run.
	haveEnv = "CLIENTTESTS_HAVE"
	// varPrefix starts a variable that fills ${NAME} in the scenarios, as
	// -var NAME=value does for run.
	varPrefix = "CLIENTTESTS_VAR_"
	// scratchDir is where a client and its driver keep what they write
	// besides the run's folder: the client's profile, its temporary files
	// and the display's lock. It is the container's own, and a run starts
	// with it empty.
	scratchDir = "/tmp"
)

func runClientService(args []string) (verdict int) {
	flags := flag.NewFlagSet("client", flag.ExitOnError)
	configPath := flags.String("config", consumerDir+"/clienttests.json", "the server's config")
	expectedDir := flags.String("expected", consumerDir+"/expected", "the expected results, one file a client surface")
	have := flags.String("have", os.Getenv(haveEnv), "comma-separated things the run provides that scenarios may need, such as a backend")
	cache := flags.String("cache", cacheDir, "the folder that keeps the clients between runs")
	pinsPath := flags.String("pins", imagePins, "the file of KEY=value pins")
	version := flags.String("version", "", "the version to fetch; the pins file's when empty")
	_ = flags.Parse(args)
	if flags.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: clienttests client [-config F] [-expected D] [-have LIST] CLIENT")
		return 2
	}
	client := flags.Arg(0)
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "client:", err)
		return 1
	}

	config, skipped, err := prepare(*configPath, splitList(*have), os.Environ(), mounted)
	if err != nil {
		return fail(err)
	}
	// Whatever the run leaves in its folder, and however it ends, is given
	// to the owner of the consumer's config (owner.go).
	defer handOver(outDir, *configPath)
	// The run's folder holds this run alone: the traffic log is appended to.
	if err := emptyFolder(outDir); err != nil {
		return fail(err)
	}
	// The client reaches a stdio server through serve, and an HTTP server
	// through the proxy that this process runs for the whole run.
	stopProxy, err := connectServer(os.Getenv(relayEnv), clientProxyAddress, mounted, filepath.Join(outDir, "tap.jsonl"))
	if err != nil {
		return fail(err)
	}
	defer stopProxy()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	dir, fetched, err := fetchClient(ctx, client, *version, *cache, *pinsPath)
	cancel()
	if err != nil {
		return fail(err)
	}

	started := time.Now()
	driven := drive(client, dir, fetched)
	run, err := record.LoadRun(outDir)
	if err != nil {
		return fail(fmt.Errorf("the driver left no account of what it ran (it ended with %d): %w", driven, err))
	}
	skip(&run, skipped, started)
	records := record.Records(config, run)
	if err := writeJSON(filepath.Join(outDir, "records.json"), records); err != nil {
		return fail(err)
	}
	matrix := "# MCP Apps views in " + client + "\n\nMeasured by `clienttests client`; nothing here is written by hand.\n\n" + record.Matrix(records)
	if err := os.WriteFile(filepath.Join(outDir, "matrix.md"), []byte(matrix), 0o644); err != nil {
		return fail(err)
	}

	if driven != 0 {
		fmt.Printf("clienttests: the %s driver ended with %d; its log and screenshots are in the run's folder\n", client, driven)
		verdict = 1
	}
	if len(records) == 0 {
		fmt.Println("clienttests: the run recorded no client surface: no scenario ran")
		return 1
	}
	found := make([]record.FoundRecord, 0, len(records))
	for _, r := range records {
		found = append(found, record.FoundRecord{Record: r, Dir: outDir})
	}
	differences, err := judge(*expectedDir, found)
	if err != nil {
		return fail(err)
	}
	unrecorded, err := unrecordedSurfaces(*expectedDir, client, records)
	if err != nil {
		return fail(err)
	}
	differences = append(differences, unrecorded...)
	fmt.Println(record.Summary(differences, len(found)))
	for _, d := range differences {
		fmt.Println("  " + d.String())
	}
	if len(differences) > 0 {
		fmt.Println("A difference is a change of behaviour: fix it, or, when it is meant, accept the run's records.json with clienttests verify -accept and say why in the change.")
		verdict = 1
	}
	stale, err := staleNotes(*expectedDir, found)
	if err != nil {
		return fail(err)
	}
	printStaleNotes(stale)
	return verdict
}

// unrecordedSurfaces is a difference for each surface of client that dir
// expects and the run did not record: a surface the driver never reached.
func unrecordedSurfaces(dir, client string, records []record.Record) ([]record.Difference, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	var differences []record.Difference
	for _, file := range files {
		content, err := os.ReadFile(file) //nolint:gosec // the consumer's expected results
		if err != nil {
			return nil, err
		}
		var expected record.Expected
		if err := json.Unmarshal(content, &expected); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(file), err)
		}
		if expected.Client != client || slices.ContainsFunc(records, func(r record.Record) bool { return r.Surface == expected.Surface }) {
			continue
		}
		differences = append(differences, record.Difference{Client: client, Surface: expected.Surface,
			Expected: "a record of the surface (" + filepath.Base(file) + ")", Got: "none: the driver ran no scenario there", Evidence: outDir})
	}
	return differences, nil
}

// prepare writes the config the driver reads: the consumer's, its variables
// filled from the environment, with the scenarios the run can serve. It
// writes the relay's address beside it, for a client that starts its MCP
// servers without the container's environment. Both go into dir. It returns
// the filled config and the scenarios skipped.
func prepare(configPath string, have, environ []string, dir string) (record.Config, []record.Scenario, error) {
	config, err := record.LoadConfig(configPath)
	if err != nil {
		return config, nil, err
	}
	if config, err = fill(config, varsOf(environ), have); err != nil {
		return config, nil, err
	}
	address := ""
	for _, entry := range environ {
		if value, ok := strings.CutPrefix(entry, relayEnv+"="); ok {
			address = value
		}
	}
	if address == "" {
		return config, nil, fmt.Errorf("%s names no relay: the server runs in a container of its own, such as server.clienttests-vscode:7000", relayEnv)
	}
	runnable, skipped := serveable(config.Scenarios, have)
	driven := config
	driven.Scenarios = runnable
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return config, nil, err
	}
	if err := writeJSON(filepath.Join(dir, filepath.Base(configFile)), driven); err != nil {
		return config, nil, err
	}
	return config, skipped, os.WriteFile(filepath.Join(dir, filepath.Base(relayFile)), []byte(address+"\n"), 0o644)
}

// varsOf reads CLIENTTESTS_VAR_NAME=value entries as NAME=value.
func varsOf(environ []string) map[string]string {
	vars := map[string]string{}
	for _, entry := range environ {
		if rest, ok := strings.CutPrefix(entry, varPrefix); ok {
			if name, value, ok := strings.Cut(rest, "="); ok && name != "" {
				vars[name] = value
			}
		}
	}
	return vars
}

// drive runs the client's driver from the harness and returns its exit code,
// passing on the signal that stops the project. The driver starts in a home
// that is new, $HOME: a container that ran before, which `docker compose up`
// starts again, gives the client nothing of the earlier run.
func drive(client, dir, version string) int {
	home, err := newHome(scratchDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "client:", err)
		return 1
	}
	driver := exec.Command("sh", filepath.Join(harnessDir, client, "entrypoint.sh"))
	driver.Env = append(os.Environ(), "HOME="+home, "CLIENTTESTS_CLIENT_DIR="+dir, "CLIENTTESTS_CLIENT_VERSION="+version)
	driver.Stdout, driver.Stderr = os.Stdout, os.Stderr
	if err := driver.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "client:", err)
		return 1
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, os.Interrupt)
	defer signal.Stop(stop)
	go func() {
		for sig := range stop {
			_ = driver.Process.Signal(sig)
		}
	}()
	if err := driver.Wait(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode()
		}
		return 1
	}
	return 0
}

// newHome empties scratch, where an earlier run in this container left its
// client's profile, its temporary files and its display's lock, and makes
// the home in it that the driver and the client start with. A client that
// finds a profile is not the client a person installs: Codex opens the last
// conversation again, with its view.
func newHome(scratch string) (string, error) {
	if err := emptyFolder(scratch); err != nil {
		return "", fmt.Errorf("what an earlier run left in %s cannot be removed, so start a new container, with docker compose up --force-recreate: %w", scratch, err)
	}
	home := filepath.Join(scratch, "home")
	return home, os.Mkdir(home, 0o755)
}

// emptyFolder removes what dir holds, and not dir, which is a mount.
func emptyFolder(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func writeJSON(path string, value any) error {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(encoded, '\n'), 0o644)
}
