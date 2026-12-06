package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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
	client := flags.String("client", "", "vscode, claude-desktop, codex or claude-code")
	serverBinary := flags.String("server-binary", "", "the server, built for linux/amd64")
	envFile := flags.String("env", "", "a file of the server's environment, such as its address and credentials")
	have := flags.String("have", "", "comma-separated things the run provides that scenarios may need, such as bitbucket")
	out := flags.String("out", "", "the run's folder; .tmp/clienttests/<client> when empty")
	harness := flags.String("harness", "tools/clienttests", "the harness's source folder")
	imageName := flags.String("image", "", "the image to build and run; clienttests-<client> when empty, so two runs of one client can differ")
	pinsPath := flags.String("pins", defaultPins, "the file of KEY=value pins; each one the client's Dockerfile declares as an ARG goes to docker build")
	vars := map[string]string{}
	flags.Func("var", "NAME=value: fill ${NAME} in the scenarios, such as an id the seeding made; may repeat", func(given string) error {
		name, value, ok := strings.Cut(given, "=")
		if !ok || name == "" {
			return fmt.Errorf("-var takes NAME=value, not %q", given)
		}
		vars[name] = value
		return nil
	})
	_ = flags.Parse(args)
	extra, known := clients[*client]
	if !known {
		return fmt.Errorf("unknown client %q", *client)
	}
	if *serverBinary == "" {
		return fmt.Errorf("-server-binary is required")
	}
	config, err := record.LoadConfig(*configPath)
	if err == nil {
		config, err = fill(config, vars)
	}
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
	imageDir := filepath.Join(*harness, "clients", *client)
	buildArgs, err := clientBuildArgs(*pinsPath, filepath.Join(imageDir, "Dockerfile"))
	if err != nil {
		return err
	}
	step(strings.TrimSpace("building " + image + " " + strings.Join(buildArgs, " ")))
	build = exec.Command("docker", append(append([]string{"build", "-t", image}, buildArgs...), imageDir)...)
	if err := attached(build); err != nil {
		return err
	}
	step("running " + image)
	started := time.Now()
	// A name and a label say what a container is when one is left behind.
	dockerArgs := append([]string{"run", "--rm", "--init", "--shm-size=1g",
		"--name", fmt.Sprintf("%s-%d", image, time.Now().Unix()), "--label", "clienttests.client=" + *client}, extra...)
	// A driver's mode, such as DRIVE=calibrate, passes through.
	if drive := os.Getenv("DRIVE"); drive != "" {
		if !driveMode.MatchString(drive) {
			return fmt.Errorf("DRIVE=%q: a driver's mode is a plain word, such as calibrate", drive)
		}
		dockerArgs = append(dockerArgs, "-e", "DRIVE="+drive)
	}
	dockerArgs = append(dockerArgs, hostGateway()...)
	dockerArgs = append(dockerArgs, "-v", bin+":"+mounted+":ro", "-v", logs+":"+outDir, image)
	runErr := attached(exec.Command("docker", dockerArgs...)) //nolint:gosec // docker with the arguments built above; DRIVE is checked to be a plain word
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

// clientBuildArgs hands the client's image the pins its Dockerfile declares,
// so the version it installs is the one the pins file names, not the
// Dockerfile's default. An empty pins path passes none.
func clientBuildArgs(pinsPath, dockerfile string) ([]string, error) {
	if pinsPath == "" {
		return nil, nil
	}
	pins, err := os.ReadFile(pinsPath)
	if err != nil {
		return nil, fmt.Errorf("reading the pins: %w", err)
	}
	declared, err := os.ReadFile(dockerfile)
	if err != nil {
		return nil, err
	}
	args, err := pinBuildArgs(parsePins(pins), dockerfileArgs(declared))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", dockerfile, err)
	}
	return args, nil
}

// hostGateway lets the container reach the host as host.docker.internal,
// where scripts/clienttests.sh points the server at Bitbucket. Docker Desktop
// resolves that name itself; Docker Engine, as on a Linux CI runner, only when
// asked.
func hostGateway() []string {
	info, err := exec.Command("docker", "info", "--format", "{{.OperatingSystem}}").Output()
	if err != nil || !needsHostGateway(string(info)) {
		return nil
	}
	return []string{"--add-host=host.docker.internal:host-gateway"}
}

func needsHostGateway(operatingSystem string) bool {
	return !strings.Contains(operatingSystem, "Docker Desktop")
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

// driveMode is what DRIVE may hold.
var driveMode = regexp.MustCompile(`^[a-z0-9]+$`)

// fill puts each variable's value in place of ${NAME} in the scenarios, and
// fails on a ${NAME} left unfilled.
func fill(config record.Config, vars map[string]string) (record.Config, error) {
	encoded, err := json.Marshal(config.Scenarios)
	if err != nil {
		return config, err
	}
	text := string(encoded)
	for name, value := range vars {
		// A value lands in a JSON string, often in a message that holds JSON
		// itself: one that would need escaping at either level is refused.
		if strings.ContainsAny(value, "\"\\") || strings.ContainsFunc(value, func(r rune) bool { return r < ' ' }) {
			return config, fmt.Errorf("-var %s: a value may not hold quotes, backslashes or control characters", name)
		}
		text = strings.ReplaceAll(text, "${"+name+"}", value)
	}
	if at := strings.Index(text, "${"); at >= 0 {
		end := strings.Index(text[at:], "}")
		if end < 0 {
			end = len(text) - at - 1
		}
		return config, fmt.Errorf("the scenarios hold %s, which no -var fills", text[at:at+end+1])
	}
	var scenarios []record.Scenario
	if err := json.Unmarshal([]byte(text), &scenarios); err != nil {
		return config, err
	}
	config.Scenarios = scenarios
	return config, nil
}
