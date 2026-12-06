package main

import (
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

	"github.com/vriesdemichael/bitbucket-data-center-cli/tools/clienttests/record"
)

// clients are the containers under clients/, and what each needs of Docker
// beyond the defaults.
var clients = map[string][]string{
	"vscode": nil,
	"codex":  nil,
	// Claude Code's CLI draws no view: it measures what Claude Code gives the
	// model, in seconds.
	"claude-code": nil,
	// The official Claude Desktop's Chromium sandbox cannot start under
	// Docker's default seccomp profile.
	"claude-desktop": {"--security-opt", "seccomp=unconfined", "--security-opt", "apparmor=unconfined"},
}

// runClient builds the client's image, runs it with the server, and records
// what it measured.
func runClient(args []string) error {
	flags := flag.NewFlagSet("run", flag.ExitOnError)
	configPath := flags.String("config", "clienttests.json", "the server's config")
	client := flags.String("client", "", "vscode, claude-desktop or codex")
	serverBinary := flags.String("server-binary", "", "the server, built for linux/amd64")
	envFile := flags.String("env", "", "a file of the server's environment, such as its address and credentials")
	have := flags.String("have", "", "comma-separated things the run provides that scenarios may need, such as bitbucket")
	out := flags.String("out", "", "the run's folder; .tmp/clienttests/<client> when empty")
	harness := flags.String("harness", "tools/clienttests", "the harness's source folder")
	imageName := flags.String("image", "", "the image to build and run; clienttests-<client> when empty, so two runs of one client can differ")
	_ = flags.Parse(args)
	extra, known := clients[*client]
	if !known {
		return fmt.Errorf("unknown client %q", *client)
	}
	if *serverBinary == "" {
		return fmt.Errorf("-server-binary is required")
	}
	config, err := record.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if *out == "" {
		*out = filepath.Join(".tmp", "clienttests", *client)
	}
	runDir, err := filepath.Abs(*out)
	if err != nil {
		return err
	}
	bin := filepath.Join(runDir, "bin")
	logs := filepath.Join(runDir, "out")
	_ = os.RemoveAll(runDir)
	for _, dir := range []string{bin, logs} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}

	// The scenarios this run can serve; the others are recorded as skipped.
	provided := splitList(*have)
	var runnable []record.Scenario
	var skipped []record.Scenario
	for _, scenario := range config.Scenarios {
		missing := false
		for _, need := range scenario.Needs {
			if !slices.Contains(provided, need) {
				missing = true
			}
		}
		if missing {
			skipped = append(skipped, scenario)
		} else {
			runnable = append(runnable, scenario)
		}
	}
	mountedConfig := config
	mountedConfig.Scenarios = runnable
	encoded, err := json.MarshalIndent(mountedConfig, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(bin, "clienttests.json"), encoded, 0o644); err != nil { //nolint:gosec // mounted read-only
		return err
	}
	if err := copyFile(*serverBinary, filepath.Join(bin, "server"), 0o755); err != nil {
		return err
	}
	if *envFile != "" {
		if err := copyFile(*envFile, filepath.Join(bin, "server.env"), 0o600); err != nil {
			return err
		}
	}
	step("building the harness for linux")
	build := exec.Command("go", "build", "-o", filepath.Join(bin, "clienttests"), "./"+filepath.ToSlash(*harness))
	build.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0")
	if err := attached(build); err != nil {
		return err
	}
	image := "clienttests-" + *client
	if *imageName != "" {
		image = *imageName
	}
	step("building " + image)
	if err := attached(exec.Command("docker", "build", "-t", image, filepath.Join(*harness, "clients", *client))); err != nil {
		return err
	}
	step("running " + image)
	started := time.Now()
	dockerArgs := append([]string{"run", "--rm", "--init", "--shm-size=1g"}, extra...)
	dockerArgs = append(dockerArgs, "-v", bin+":"+mounted+":ro", "-v", logs+":"+outDir, image)
	runErr := attached(exec.Command("docker", dockerArgs...))
	step(fmt.Sprintf("the client ran for %s", time.Since(started).Round(time.Second)))

	run, err := record.LoadRun(logs)
	if err != nil {
		return errors.Join(fmt.Errorf("the run left no account: %w", err), runErr)
	}
	for _, scenario := range skipped {
		for _, surface := range surfaces(run.Account) {
			run.Account.Scenarios = append(run.Account.Scenarios, record.RanScenario{Name: scenario.Name, Surface: surface,
				Start: started, End: started, Status: "skipped", Note: fmt.Sprintf("needs %v", scenario.Needs)})
		}
	}
	records := record.Records(config, run)
	encodedRecords, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(logs, "records.json"), append(encodedRecords, '\n'), 0o644); err != nil { //nolint:gosec // a report
		return err
	}
	step("records in " + filepath.Join(logs, "records.json"))
	return runErr
}

func surfaces(account record.Account) []string {
	var out []string
	for _, ran := range account.Scenarios {
		if !slices.Contains(out, ran.Surface) {
			out = append(out, ran.Surface)
		}
	}
	return out
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func copyFile(from, to string, mode os.FileMode) error {
	content, err := os.ReadFile(from) //nolint:gosec // a path the person gives
	if err != nil {
		return err
	}
	return os.WriteFile(to, content, mode)
}

func attached(command *exec.Cmd) error {
	command.Stdout, command.Stderr = os.Stderr, os.Stderr
	return command.Run()
}

func step(what string) { fmt.Fprintf(os.Stderr, "== %s\n", what) }
