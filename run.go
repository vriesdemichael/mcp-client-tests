package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/record"
)

// clients are the clients the image drives, each from its folder under
// clients/, and what each needs of Docker beyond the defaults.
var clients = map[string][]string{
	"vscode": nil,
	"codex":  nil,
	"goose":  nil,
	// Claude Code's CLI draws no view: it measures what Claude Code gives the
	// model, in seconds.
	"claude-code": nil,
	// The official Claude Desktop's Chromium sandbox cannot start under
	// Docker's default seccomp profile.
	"claude-desktop": {"--security-opt", "seccomp=unconfined", "--security-opt", "apparmor=unconfined"},
}

// runClient runs the image with the client and the server, the image built
// first when this source has not built it yet, and records what it measured.
func runClient(args []string) error {
	flags := flag.NewFlagSet("run", flag.ExitOnError)
	configPath := flags.String("config", "clienttests.json", "the server's config")
	client := flags.String("client", "", "vscode, claude-desktop, codex, claude-code or goose")
	serverBinary := flags.String("server-binary", "", "the server, built for linux/amd64")
	envFile := flags.String("env", "", "a file of the server's environment, such as its address and credentials")
	have := flags.String("have", "", "comma-separated things the run provides that scenarios may need, such as bitbucket")
	out := flags.String("out", "", "the run's folder; .tmp/clienttests/<client> when empty")
	harness := flags.String("harness", ".", "the harness's source folder, which the image is built from")
	imageName := flags.String("image", "", "an image to run instead of building one from -harness")
	pinsPath := flags.String("pins", defaultPins, "the file of KEY=value pins; the client's is the version the container fetches, the image's own when empty")
	cacheVolume := flags.String("cache", "clienttests-cache", "the Docker volume that keeps the clients between runs")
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
		config, err = fill(config, vars, splitList(*have))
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

	runnable, skipped := serveable(config.Scenarios, splitList(*have))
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
	fetchArgs, err := clientVersion(*pinsPath, *client)
	if err != nil {
		return err
	}
	image := *imageName
	if image == "" {
		if image, err = buildImage(*harness); err != nil {
			return err
		}
	}
	step(strings.TrimSpace("running " + image + " " + strings.Join(append(fetchArgs, *client), " ")))
	started := time.Now()
	// A name and a label say what a container is when one is left behind.
	dockerArgs := append([]string{"run", "--rm", "--init", "--shm-size=1g",
		"--name", fmt.Sprintf("clienttests-%s-%d", *client, time.Now().Unix()), "--label", "clienttests.client=" + *client}, extra...)
	// A driver's mode, such as DRIVE=calibrate, passes through.
	if drive := os.Getenv("DRIVE"); drive != "" {
		if !driveMode.MatchString(drive) {
			return fmt.Errorf("DRIVE=%q: a driver's mode is a plain word, such as calibrate", drive)
		}
		dockerArgs = append(dockerArgs, "-e", "DRIVE="+drive)
	}
	dockerArgs = append(dockerArgs, hostGateway()...)
	dockerArgs = append(dockerArgs, "-v", bin+":"+mounted+":ro", "-v", logs+":"+outDir, "-v", *cacheVolume+":"+cacheDir, image)
	dockerArgs = append(append(dockerArgs, fetchArgs...), *client)
	runErr := attached(exec.Command("docker", dockerArgs...)) //nolint:gosec // docker with the arguments built above; DRIVE is checked to be a plain word
	step(fmt.Sprintf("the client ran for %s", time.Since(started).Round(time.Second)))

	run, err := record.LoadRun(logs)
	if err != nil {
		return errors.Join(fmt.Errorf("the run left no account: %w", err), runErr)
	}
	skip(&run, skipped, started)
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

// clientVersion is the -version flag that has the container fetch the
// client at the pins file's version; an empty pins path leaves it to the
// image's own pins.
func clientVersion(pinsPath, client string) ([]string, error) {
	if pinsPath == "" {
		return nil, nil
	}
	pins, err := os.ReadFile(pinsPath)
	if err != nil {
		return nil, fmt.Errorf("reading the pins: %w", err)
	}
	pin, _ := clientPinOf(client)
	version := parsePins(pins)[pin.Variable]
	if !validVersion.MatchString(version) {
		return nil, fmt.Errorf("%s pins %s at %q, which is not a version", pinsPath, pin.Variable, version)
	}
	return []string{"-version", version}, nil
}

// buildImage builds the image from the harness's source, once: its tag is
// the hash of what it is built from, so a run reuses the image until one of
// those files changes.
func buildImage(harness string) (string, error) {
	tag, err := imageTag(harness)
	if err != nil {
		return "", err
	}
	if exec.Command("docker", "image", "inspect", tag).Run() == nil {
		step("the image is " + tag + ", built before")
		return tag, nil
	}
	step("building " + tag)
	build := exec.Command("docker", "build", "-f", filepath.Join(harness, "image", "Dockerfile"), "-t", tag, harness)
	if err := attached(build); err != nil {
		return "", err
	}
	return tag, nil
}

// imageSources are what the image is built from, as .dockerignore lets them
// into the build: the harness's source without its tests, the drivers, the
// Dockerfile and the pins.
var imageSources = []string{"go.mod", "go.sum", ".github/tool-versions.env", "image", "clients", "proxy", "record", "scripted", "tap"}

// imageTag is clienttests:<hash of imageSources and the top-level Go files>.
func imageTag(harness string) (string, error) {
	sum := sha256.New()
	add := func(path string) error {
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(harness, path)
		if err != nil {
			return err
		}
		fmt.Fprintf(sum, "%s\x00%d\x00", filepath.ToSlash(rel), len(content))
		sum.Write(content)
		return nil
	}
	goFiles, err := filepath.Glob(filepath.Join(harness, "*.go"))
	if err != nil {
		return "", err
	}
	roots := goFiles
	for _, source := range imageSources {
		roots = append(roots, filepath.Join(harness, filepath.FromSlash(source)))
	}
	slices.Sort(roots)
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			switch {
			case errors.Is(err, fs.ErrNotExist) && path == root:
				return nil
			case err != nil:
				return err
			case entry.IsDir() && entry.Name() == "testdata":
				return filepath.SkipDir
			case entry.IsDir() || strings.HasSuffix(entry.Name(), "_test.go"):
				return nil
			}
			return add(path)
		})
		if err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("clienttests:%x", sum.Sum(nil)[:6]), nil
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

// serveable splits the scenarios into those a run can serve with what it
// has, such as a backend, and those it skips.
func serveable(scenarios []record.Scenario, have []string) (runnable, skipped []record.Scenario) {
	for _, scenario := range scenarios {
		if lacks(scenario, have) {
			skipped = append(skipped, scenario)
		} else {
			runnable = append(runnable, scenario)
		}
	}
	return runnable, skipped
}

// lacks reports whether the run lacks something the scenario needs.
func lacks(scenario record.Scenario, have []string) bool {
	return slices.ContainsFunc(scenario.Needs, func(need string) bool { return !slices.Contains(have, need) })
}

// skip puts each skipped scenario in the run's account on every surface the
// driver ran, so the record says what it needed.
func skip(run *record.Run, skipped []record.Scenario, at time.Time) {
	for _, scenario := range skipped {
		for _, surface := range surfaces(run.Account) {
			run.Account.Scenarios = append(run.Account.Scenarios, record.RanScenario{Name: scenario.Name, Surface: surface,
				Start: at, End: at, Status: "skipped", Note: fmt.Sprintf("needs %v", scenario.Needs)})
		}
	}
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

// fill puts each variable's value in place of ${NAME} in the scenarios the
// run can serve with have, and fails on a ${NAME} left unfilled in one. A
// scenario that will be skipped is left as it is: what it needs, such as a
// backend's seeded ids, is not there.
func fill(config record.Config, vars map[string]string, have []string) (record.Config, error) {
	for name, value := range vars {
		// A value lands in a JSON string, often in a message that holds JSON
		// itself: one that would need escaping at either level is refused.
		if strings.ContainsAny(value, "\"\\") || strings.ContainsFunc(value, func(r rune) bool { return r < ' ' }) {
			return config, fmt.Errorf("-var %s: a value may not hold quotes, backslashes or control characters", name)
		}
	}
	scenarios := slices.Clone(config.Scenarios)
	for i, scenario := range scenarios {
		if lacks(scenario, have) {
			continue
		}
		encoded, err := json.Marshal(scenario)
		if err != nil {
			return config, err
		}
		text := string(encoded)
		for name, value := range vars {
			text = strings.ReplaceAll(text, "${"+name+"}", value)
		}
		if at := strings.Index(text, "${"); at >= 0 {
			end := strings.Index(text[at:], "}")
			if end < 0 {
				end = len(text) - at - 1
			}
			return config, fmt.Errorf("scenario %s holds %s, which no -var fills", scenario.Name, text[at:at+end+1])
		}
		var filled record.Scenario
		if err := json.Unmarshal([]byte(text), &filled); err != nil {
			return config, err
		}
		scenarios[i] = filled
	}
	config.Scenarios = scenarios
	return config, nil
}
