package main

// The drift check tries each client's newest release before its pin moves
// (ADR-008). The workflow .github/workflows/drift.yml asks the publishers for
// their newest releases with `pins bump` on a copy of the pins file, moves the
// harness to them with `drift move`, builds the image, runs the harness's own
// consumer folders (example/) in the moved clients through the action, and
// reads the runs with `drift report`.
//
//	clienttests drift move   -to T [-pins F] [-layouts D] [-only C,...] FOLDER...
//	clienttests drift report -to T [-pins F] -out O [-run URL] FOLDER...
//
// move takes into F every client pin that T holds at another version, with
// T's checksums, which are what `pins bump` read from the publishers, so it
// needs no network. In the expected files of each FOLDER it writes the new
// version in place of the old one: the file's version, and the version where
// a check's value names it, as the client's name and version at initialize
// do. A version is the client's own fact, so moving it is accepting the
// difference that the pin move makes, with the move as the reason (ADR-005).
// The version at initialize may be that of a part of the client, which is not
// the pin's version, as Codex's MCP client's is. Such a version moves with
// the pin too: once the new version has run in FOLDER/out/<client>, move
// writes the version that the run gave in place of the old one, when the
// name beside it is the same (movePartVersion).
// A FOLDER that keeps a history (FOLDER/history, record.HistoryFolder) gets
// each expected file that moves, as it was, in the history of the old
// version first. A FOLDER that keeps pictures (FOLDER/images) gets the
// pictures of each moved surface from the new version's run in
// FOLDER/out/<client>, once there is one, and the old pictures go to the
// history too. It renames
// the client's layout file to the new version. -only limits the moves to
// some clients, by their folders under clients/.
//
// report judges each client that T moves, in every FOLDER/out that a run of
// the moved clients left, against FOLDER/expected with the version moved as
// move would move it, the version of a part at initialize too. It writes
// O/passed and O/differed, a line
// "client old new branch" each, and the text of the pull requests:
// O/pass.title and O/pass.md for the clients that passed in every folder, and
// O/<client>.title and O/<client>.md for each client that differed.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/vriesdemichael/mcp-client-tests/record"
)

// passBranch is the branch of the pull request that moves the pins of the
// clients that passed. The workflow writes it anew on every run.
const passBranch = "drift/pins"

// A pinMove is a client whose pin moves from Old to New.
type pinMove struct {
	Pin      clientPin
	Old, New string
}

// branch is the branch of a draft pull request for a client that differed:
// one for each client and version, which the workflow creates once and then
// leaves to the person who fixes the difference.
func (m pinMove) branch() string {
	return "drift/" + m.Pin.Client + "-" + strings.NewReplacer(":", "_", "~", "_").Replace(m.New)
}

func (m pinMove) String() string {
	return m.Pin.Name + " " + m.New
}

func runDrift(args []string) error {
	usage := errors.New("usage: clienttests drift move|report -to F [-pins F] [flags] FOLDER [FOLDER]")
	if len(args) == 0 {
		return usage
	}
	flags := flag.NewFlagSet("drift "+args[0], flag.ExitOnError)
	to := flags.String("to", "", "the pins to move to: a copy of the pins file that pins bump moved")
	pinsPath := flags.String("pins", defaultPins, "the pins file the moves start from")
	switch args[0] {
	case "move":
		layouts := flags.String("layouts", "clients", "the folder of the clients' drivers and layout files")
		only := flags.String("only", "", "move only these clients, separated by commas")
		_ = flags.Parse(args[1:])
		if *to == "" {
			return usage
		}
		return driftMove(os.Stdout, *pinsPath, *to, *layouts, splitList(*only), flags.Args())
	case "report":
		out := flags.String("out", "", "the folder to write the verdict and the pull requests' text to")
		run := flags.String("run", "", "the address of the workflow run, for the pull requests' text")
		_ = flags.Parse(args[1:])
		if *to == "" || *out == "" || flags.NArg() == 0 {
			return usage
		}
		return driftReport(os.Stdout, *pinsPath, *to, *out, *run, flags.Args())
	}
	return usage
}

// readPins reads a pins file and its pins.
func readPins(path string) ([]byte, map[string]string, error) {
	content, err := os.ReadFile(path) //nolint:gosec // a pins file the caller names
	if err != nil {
		return nil, nil, err
	}
	return content, parsePins(content), nil
}

// pinMoves are the clients that to pins at another version than from, in
// clientPins' order, and only those named in only when it names any.
func pinMoves(from, to map[string]string, only []string) ([]pinMove, error) {
	var moves []pinMove
	for _, name := range only {
		if _, known := clientPinOf(name); !known {
			return nil, fmt.Errorf("-only names %q, which is not a client", name)
		}
	}
	for _, pin := range clientPins {
		version, ok := to[pin.Variable]
		if !ok || version == from[pin.Variable] || (len(only) > 0 && !slices.Contains(only, pin.Client)) {
			continue
		}
		if from[pin.Variable] == "" {
			return nil, fmt.Errorf("the pins file has no %s to move to %s", pin.Variable, version)
		}
		moves = append(moves, pinMove{Pin: pin, Old: from[pin.Variable], New: version})
	}
	return moves, nil
}

// A fileChange writes Content to Path when Path is set, and removes Removed
// when it is set: a layout file renamed to a new version, or an image that
// the new version has none of.
type fileChange struct {
	Path    string
	Content []byte
	Removed string
}

// driftMove moves the pins file at pinsPath, and the expected files and
// layout files that name a client's version, to the versions pinned in toPath.
// It works out every change before it writes any.
func driftMove(out io.Writer, pinsPath, toPath, layouts string, only, folders []string) error {
	content, pinned, err := readPins(pinsPath)
	if err != nil {
		return err
	}
	_, newest, err := readPins(toPath)
	if err != nil {
		return err
	}
	for _, folder := range folders {
		// A folder named by mistake would otherwise move nothing in silence.
		if info, err := os.Stat(filepath.Join(folder, "expected")); err != nil || !info.IsDir() {
			return fmt.Errorf("%s has no expected/ folder, so it is not a consumer folder", folder)
		}
	}
	moves, err := pinMoves(pinned, newest, only)
	if err != nil || len(moves) == 0 {
		return err
	}
	values := map[string]string{}
	var changes []fileChange
	for _, move := range moves {
		values[move.Pin.Variable] = move.New
		values[move.Pin.checksumsVariable()] = newest[move.Pin.checksumsVariable()]
		layout, err := movedLayout(layouts, move)
		if err != nil {
			return err
		}
		if layout != nil {
			changes = append(changes, *layout)
		}
		for _, folder := range folders {
			expected, err := movedExpected(folder, move)
			if err != nil {
				return err
			}
			changes = append(changes, expected...)
		}
	}
	// setPins checks the checksums before anything is written.
	if _, err := setPins(content, values); err != nil {
		return fmt.Errorf("%s: %w", toPath, err)
	}
	for _, change := range changes {
		if change.Path != "" {
			if err := os.MkdirAll(filepath.Dir(change.Path), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(change.Path, change.Content, 0o644); err != nil { //nolint:gosec // files of the repository
				return err
			}
		}
		if change.Removed != "" {
			if err := os.Remove(change.Removed); err != nil {
				return err
			}
		}
	}
	return movePins(out, pinsPath, content, pinned, values)
}

// movedLayout renames a client's layout file from the old version to the new
// one, with its "release" set to the new version. A client with a layout file
// for the new version keeps it. A client without one for the old version has
// none to move: Claude Code's CLI has no window, and a driver without a file
// for its version tries its newest one.
func movedLayout(layouts string, move pinMove) (*fileChange, error) {
	dir := filepath.Join(layouts, move.Pin.Client)
	newPath := filepath.Join(dir, "layout-"+move.New+".json")
	if _, err := os.Stat(newPath); err == nil {
		return nil, nil
	}
	oldPath := filepath.Join(dir, "layout-"+move.Old+".json")
	content, err := os.ReadFile(oldPath) //nolint:gosec // a layout file of the repository
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	release := regexp.MustCompile(`("release"\s*:\s*")` + regexp.QuoteMeta(move.Old) + `"`)
	if at := release.FindSubmatchIndex(content); at != nil {
		content = slices.Concat(content[:at[3]], []byte(move.New+`"`), content[at[1]:])
	}
	return &fileChange{Path: newPath, Content: content, Removed: oldPath}, nil
}

// movedExpected are the expected files in folder/expected of the moved
// client, with the new version written in place of the old one. A file the
// move does not change is left out. In a folder that keeps a history
// (record.KeepsHistory), each file that moves from the old version is kept
// there first, as it is.
func movedExpected(folder string, move pinMove) ([]fileChange, error) {
	expectedDir := filepath.Join(folder, "expected")
	files, err := filepath.Glob(filepath.Join(expectedDir, "*.json"))
	if err != nil {
		return nil, err
	}
	keep, history := record.KeepsHistory(expectedDir), record.HistoryFolder(expectedDir)
	runs, err := movedRuns(folder, move)
	if err != nil {
		return nil, err
	}
	var config record.Config
	if record.KeepsImages(expectedDir) {
		if config, err = folderConfig(expectedDir); err != nil {
			return nil, err
		}
	}
	var changes []fileChange
	for _, file := range files {
		content, err := os.ReadFile(file) //nolint:gosec // an expected file of the repository
		if err != nil {
			return nil, err
		}
		var expected record.Expected
		if err := json.Unmarshal(content, &expected); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		if expected.Client != move.Pin.Client {
			continue
		}
		// The new version's run of this surface, where it has run.
		var run *record.FoundRecord
		if expected.Version != move.Old {
			fmt.Fprintf(os.Stderr, "%s expects %s %s, not the pin %s, so its version stays and the run will show it\n", file, expected.Client, expected.Version, move.Old)
		} else {
			for i := range runs {
				if runs[i].Record.Client == expected.Client && runs[i].Record.Surface == expected.Surface && runs[i].Record.Version == move.New {
					run = &runs[i]
				}
			}
			if keep {
				// The old version's results, as they were reviewed.
				changes = append(changes, fileChange{Path: record.HistoryPath(history, expected.Client, expected.Version, expected.Surface), Content: content})
			}
			if record.KeepsImages(expectedDir) {
				// The pictures of the new version's run.
				moved, err := movedPictures(expectedDir, expected.Client, expected.Surface, expected.Version, keep, run, config)
				if err != nil {
					return nil, err
				}
				changes = append(changes, moved...)
			}
		}
		moveExpectedVersion(&expected, move.Old, move.New)
		if run != nil {
			movePartVersion(&expected, run.Record)
		}
		encoded, err := json.MarshalIndent(expected, "", "  ")
		if err != nil {
			return nil, err
		}
		encoded = append(encoded, '\n')
		if !bytes.Equal(encoded, content) {
			changes = append(changes, fileChange{Path: file, Content: encoded})
		}
	}
	return changes, nil
}

// movedRuns are the records that a run of the moved client left in
// folder/out/<client>, as the action and the drift workflow leave them;
// none before the client has run.
func movedRuns(folder string, move pinMove) ([]record.FoundRecord, error) {
	out := filepath.Join(folder, "out", move.Pin.Client)
	if _, err := os.Stat(out); err != nil {
		return nil, nil
	}
	return record.FindRecords(out)
}

// moveExpectedVersion writes the new version in place of the old one in an
// expected file: its version, when it is the old one, and every check's
// value where the old version stands as a version of its own.
func moveExpectedVersion(expected *record.Expected, old, new string) {
	if expected.Version == old {
		expected.Version = new
	}
	for i := range expected.Checks {
		expected.Checks[i].Value = replaceVersion(expected.Checks[i].Value, old, new)
	}
}

// replaceVersion replaces old with new in value wherever old is not part of a
// longer number: "claude-code 2.1.337" becomes "claude-code 2.1.340", and
// "12.1.3370" stays.
func replaceVersion(value, old, new string) string {
	if old == "" || old == new {
		return value
	}
	edge := func(i int) bool { return i < 0 || i >= len(value) || !(isDigit(value[i]) || value[i] == '.') }
	var out strings.Builder
	last := 0
	for from := 0; ; {
		i := strings.Index(value[from:], old)
		if i < 0 {
			break
		}
		i += from
		end := i + len(old)
		if edge(i-1) && edge(end) {
			out.WriteString(value[last:i])
			out.WriteString(new)
			last, from = end, end
		} else {
			from = i + 1
		}
	}
	out.WriteString(value[last:])
	return out.String()
}

// initializeCheck is the check whose value is the name and the version that
// the client gives at initialize, with a space between them (record/record.go).
const initializeCheck = "connection.initialize"

// movePartVersion writes, in an expected file whose version is the run's, the
// version that the run gave at initialize in place of the expected one, and
// says what it replaced with what. It does so only when the two values give
// the same name and each ends in a version, and the check's status is the
// same: the client then names the version of a part of it, which moves with
// the pin as the pin's own version does. Another name, another status, or a
// check that is compared by status stays as it is, for the run to be judged
// by.
func movePartVersion(expected *record.Expected, got record.Record) (old, new string, moved bool) {
	if expected.Client != got.Client || expected.Surface != got.Surface || expected.Version != got.Version {
		return "", "", false
	}
	at := slices.IndexFunc(expected.Checks, func(c record.ExpectedCheck) bool { return c.ID == initializeCheck })
	gave := slices.IndexFunc(got.Checks, func(c record.Check) bool { return c.ID == initializeCheck })
	if at < 0 || gave < 0 {
		return "", "", false
	}
	want, have := &expected.Checks[at], got.Checks[gave]
	if want.Match == "status" || want.Status != have.Status || !sameNameOtherVersion(want.Value, have.Value) {
		return "", "", false
	}
	old, want.Value = want.Value, have.Value
	return old, have.Value, true
}

// sameNameOtherVersion says whether a and b are each a name and a version,
// with the same name and another version: "codex-mcp-client 0.174.0" and
// "codex-mcp-client 0.176.0-alpha.10". A version is the value's last word,
// and starts with a digit.
func sameNameOtherVersion(a, b string) bool {
	split := func(value string) (name, version string, ok bool) {
		i := strings.LastIndex(value, " ")
		if i <= 0 || i+1 >= len(value) || !isDigit(value[i+1]) {
			return "", "", false
		}
		return value[:i], value[i+1:], true
	}
	nameA, versionA, okA := split(a)
	nameB, versionB, okB := split(b)
	return okA && okB && nameA == nameB && versionA != versionB
}

// A folderRun is what a run of one moved client left in a consumer folder.
type folderRun struct {
	Folder string
	// Records is how many client surfaces the run recorded.
	Records     int
	Differences []record.Difference
	// Exit is the client's exit code as the action wrote it to
	// out/logs/<client>.exit; empty when the action did not run it there.
	Exit string
	// Lines are the lines of the client's log that say why it failed: a
	// layout drift, a driver that ended with an error, an error.
	Lines []string
	// Drift are the drift-* files a driver wrote when it could not find
	// something in the client.
	Drift  []string
	Matrix string
	// Parts are the versions of a part of the client that moved with the
	// pin, each as "old -> new", once.
	Parts []string
	// PartsVerdict says that the client's exit code of 1 is its verdict on
	// the versions in Parts and on nothing else. The client's container
	// judged the run against the expected files as they were before the run
	// gave those versions, so they are all it found to differ.
	PartsVerdict bool
}

func (r folderRun) passed() bool {
	return r.Records > 0 && len(r.Differences) == 0 && (r.Exit == "" || r.Exit == "0" || r.PartsVerdict)
}

// A driftVerdict is one moved client's runs, in every folder.
type driftVerdict struct {
	Move pinMove
	Runs []folderRun
}

func (v driftVerdict) passed() bool {
	for _, run := range v.Runs {
		if !run.passed() {
			return false
		}
	}
	return len(v.Runs) > 0
}

// judgeDrift reads what a run of a moved client left in folder/out and judges
// it against folder/expected, with the version moved, and the version of a
// part that the run gave at initialize (movePartVersion).
func judgeDrift(folder string, move pinMove) (folderRun, error) {
	run := folderRun{Folder: folder}
	client := move.Pin.Client
	out := filepath.Join(folder, "out", client)
	logs := filepath.Join(folder, "out", "logs")
	var found []record.FoundRecord
	if _, err := os.Stat(out); err == nil {
		if found, err = record.FindRecords(out); err != nil {
			return run, err
		}
	}
	run.Records = len(found)
	expectedDir := filepath.Join(folder, "expected")
	// What the client's container found to differ and the report does not:
	// one difference for each surface whose part's version moved.
	var parts []record.Difference
	differences, err := judgeAdjusted(expectedDir, found, func(e *record.Expected, got record.Record) {
		pinned := e.Version == move.Old
		moveExpectedVersion(e, move.Old, move.New)
		if !pinned {
			return
		}
		if old, new, moved := movePartVersion(e, got); moved {
			parts = append(parts, record.Difference{Client: got.Client, Surface: got.Surface})
			if part := old + " -> " + new; !slices.Contains(run.Parts, part) {
				run.Parts = append(run.Parts, part)
			}
		}
	})
	if err != nil {
		return run, err
	}
	records := make([]record.Record, 0, len(found))
	for _, f := range found {
		records = append(records, f.Record)
	}
	unrecorded, err := unrecordedSurfaces(expectedDir, client, records)
	if err != nil {
		return run, err
	}
	run.Differences = append(differences, unrecorded...)
	if exit, err := os.ReadFile(filepath.Join(logs, client+".exit")); err == nil { //nolint:gosec // the action's own file
		if fields := strings.Fields(string(exit)); len(fields) > 0 {
			run.Exit = fields[0]
		}
	}
	if log, err := os.ReadFile(filepath.Join(logs, client+".log")); err == nil { //nolint:gosec // the action's own file
		run.Lines = whyLines(log)
		// The container ends with 1 for a difference, and for a driver or a
		// run that failed, which the log's lines tell apart. Its verdict is
		// on the parts' versions alone when it counted as many differences
		// as there are parts that moved, in their surfaces, and the log
		// gives no other reason.
		run.PartsVerdict = run.Exit == "1" && len(parts) > 0 && len(run.Differences) == 0 && len(run.Lines) == 0 &&
			hasLine(log, record.Summary(parts, len(found)))
	}
	if run.Drift, err = filepath.Glob(filepath.Join(out, "drift-*")); err != nil {
		return run, err
	}
	for i, file := range run.Drift {
		run.Drift[i] = filepath.Base(file)
	}
	if matrix, err := os.ReadFile(filepath.Join(out, "matrix.md")); err == nil { //nolint:gosec // the run's own file
		run.Matrix = string(matrix)
	}
	return run, nil
}

// composePrefix is what Docker Compose puts before each line of a service's
// output, such as "vscode-1  | ".
var composePrefix = regexp.MustCompile(`^[^|]*\| `)

// whyLines are the lines of a client's Compose log that say why its run
// failed, each once: a layout drift, the driver's end, an error of
// `clienttests client`. The differences themselves are judged anew.
func whyLines(log []byte) []string {
	var lines []string
	scanner := bufio.NewScanner(bytes.NewReader(log))
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(composePrefix.ReplaceAllString(scanner.Text(), ""))
		why := strings.Contains(line, "layout drift at:") || strings.HasPrefix(line, "client: ") ||
			(strings.HasPrefix(line, "clienttests: ") && !strings.HasPrefix(line, "clienttests verify:"))
		if why && !slices.Contains(lines, line) {
			lines = append(lines, line)
		}
	}
	return lines
}

// hasLine says whether a client's Compose log holds line as a whole line.
func hasLine(log []byte, line string) bool {
	scanner := bufio.NewScanner(bytes.NewReader(log))
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	for scanner.Scan() {
		if strings.TrimSpace(composePrefix.ReplaceAllString(scanner.Text(), "")) == line {
			return true
		}
	}
	return false
}

// driftReport judges every client that toPath moves and writes the verdict
// and the pull requests' text to outDir.
func driftReport(stdout io.Writer, pinsPath, toPath, outDir, runURL string, folders []string) error {
	_, pinned, err := readPins(pinsPath)
	if err != nil {
		return err
	}
	_, newest, err := readPins(toPath)
	if err != nil {
		return err
	}
	moves, err := pinMoves(pinned, newest, nil)
	if err != nil {
		return err
	}
	if len(moves) == 0 {
		return fmt.Errorf("%s pins no client at another version than %s", toPath, pinsPath)
	}
	var passed, differed []driftVerdict
	for _, move := range moves {
		verdict := driftVerdict{Move: move}
		for _, folder := range folders {
			run, err := judgeDrift(folder, move)
			if err != nil {
				return err
			}
			verdict.Runs = append(verdict.Runs, run)
		}
		if verdict.passed() {
			passed = append(passed, verdict)
			fmt.Fprintf(stdout, "%s %s %s: passed\n", move.Pin.Client, move.Old, move.New)
		} else {
			differed = append(differed, verdict)
			fmt.Fprintf(stdout, "%s %s %s: differs\n", move.Pin.Client, move.Old, move.New)
		}
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	files := map[string]string{"passed": verdictLines(passed, true), "differed": verdictLines(differed, false)}
	if len(passed) > 0 {
		files["pass.title"] = passTitle(passed) + "\n"
		files["pass.md"] = passBody(passed, differed, folders, runURL)
	}
	for _, verdict := range differed {
		client := verdict.Move.Pin.Client
		files[client+".title"] = "feat: move the pin to " + verdict.Move.String() + "\n"
		files[client+".md"] = differedBody(verdict, runURL)
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(outDir, name), []byte(content), 0o644); err != nil { //nolint:gosec // the report the workflow reads
			return err
		}
	}
	return nil
}

// verdictLines are "client old new branch" lines, the form the workflow reads.
func verdictLines(verdicts []driftVerdict, pass bool) string {
	var b strings.Builder
	for _, v := range verdicts {
		branch := passBranch
		if !pass {
			branch = v.Move.branch()
		}
		fmt.Fprintf(&b, "%s %s %s %s\n", v.Move.Pin.Client, v.Move.Old, v.Move.New, branch)
	}
	return b.String()
}

func passTitle(passed []driftVerdict) string {
	names := make([]string, 0, len(passed))
	for _, v := range passed {
		names = append(names, v.Move.String())
	}
	switch len(names) {
	case 1:
		return "feat: move the pin to " + names[0]
	default:
		return "feat: move the pins to " + strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	}
}

// checksNote says why the pull request's checks do not start, and how to
// start them.
const checksNote = "The workflow opened this pull request with its own token, and GitHub starts no workflow for what that token does, so the pull request's checks do not run on their own."

func passBody(passed, differed []driftVerdict, folders []string, runURL string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "The drift check tried each client's newest release in place of its pin, with the harness's own consumer folders (%s). These clients measured what their expected files hold, apart from the client's version and the version of a part that the client gives at `initialize`:\n\n", codeList(folders))
	b.WriteString("| Client | Pin | Release tried |\n|---|---|---|\n")
	for _, v := range passed {
		fmt.Fprintf(&b, "| %s | %s | %s |\n", v.Move.Pin.Name, v.Move.Old, v.Move.New)
	}
	b.WriteString("\nThis pull request moves their pins, with the checksums their publishers give for the new versions. It writes the new version in their expected files, in the file's version and where a check's value names the version, and it renames each layout file to the new version, because the run found everything with it.")
	if kept := historyFolders(folders); len(kept) > 0 {
		fmt.Fprintf(&b, " It keeps the expected files of the old versions, as they were, in %s.", codeList(kept))
	}
	if images := imageFolders(folders); len(images) > 0 {
		fmt.Fprintf(&b, " In %s it writes each moved client surface's pictures from the drift run, and keeps the old ones in the history.", codeList(images))
	}
	b.WriteString("\n\n")
	if parts := partsOf(passed); len(parts) > 0 {
		fmt.Fprintf(&b, "At `initialize` a client may give the version of a part of it, which is not the pin's version. That version moves with the pin when the name beside it stays the same, so this pull request writes what the run gave: %s.\n\n", strings.Join(parts, "; "))
	}
	if runURL != "" {
		fmt.Fprintf(&b, "The run: %s\n\n", runURL)
	}
	if len(differed) > 0 {
		b.WriteString("These clients differed, so each has a draft pull request of its own:")
		for _, v := range differed {
			fmt.Fprintf(&b, " %s (`%s`)", v.Move, v.Move.branch())
		}
		b.WriteString(".\n\n")
	}
	b.WriteString("A release that carries this change says in its note's `## Checks` section that these client versions changed, because a consumer accepts its expected files again for them (ADR-008).\n\n")
	b.WriteString(checksNote + " The drift run above ran these clients with these files. To run the checks as well, close the pull request and reopen it.\n")
	return b.String()
}

// partsOf are the versions of a part that moved with the pins of verdicts,
// each once, as "Client: `old` to `new`".
func partsOf(verdicts []driftVerdict) []string {
	var parts []string
	for _, v := range verdicts {
		for _, run := range v.Runs {
			for _, part := range run.Parts {
				old, new, _ := strings.Cut(part, " -> ")
				if text := fmt.Sprintf("%s: `%s` to `%s`", v.Move.Pin.Name, old, new); !slices.Contains(parts, text) {
					parts = append(parts, text)
				}
			}
		}
	}
	return parts
}

// The most of a matrix and of a list of differences a pull request's text
// holds; GitHub refuses a text longer than 65536 characters. The artifact
// holds the whole.
const (
	matrixCut      = 20000
	differencesCut = 60
)

func differedBody(v driftVerdict, runURL string) string {
	client := v.Move.Pin.Client
	var b strings.Builder
	fmt.Fprintf(&b, "The drift check tried %s, the newest release, in place of the pin, %s. The run differs from the expected results, so the pin does not move until the difference is fixed, or accepted with its reason (ADR-005).\n\n", v.Move, v.Move.Old)
	b.WriteString("This branch moves the pin as a pull request that passed would: the pin with its checksums, the version in the expected files, and the layout file renamed to the new version.")
	folders := make([]string, 0, len(v.Runs))
	for _, run := range v.Runs {
		folders = append(folders, run.Folder)
	}
	if kept := historyFolders(folders); len(kept) > 0 {
		fmt.Fprintf(&b, " It keeps the old version's expected files, as they were, in %s.", codeList(kept))
	}
	if images := imageFolders(folders); len(images) > 0 {
		fmt.Fprintf(&b, " In %s it writes the pictures from the drift run, which differed: when the difference is fixed rather than accepted, write them again from a run that is as expected, with `clienttests images`.", codeList(images))
	}
	if runURL != "" {
		fmt.Fprintf(&b, " The run: %s. Its artifacts `drift-out-<folder>` hold each folder's `out/`: the client's logs, screenshots, `records.json`, and the `drift-*` files of a layout drift.", runURL)
	}
	b.WriteString("\n\n## What differs\n")
	for _, run := range v.Runs {
		fmt.Fprintf(&b, "\n### In `%s`\n\n", run.Folder)
		if run.Records == 0 {
			b.WriteString("The run recorded no client surface.\n\n")
		}
		if run.Exit != "" && run.Exit != "0" {
			fmt.Fprintf(&b, "The client's run ended with %s.\n\n", run.Exit)
		}
		if len(run.Drift) > 0 {
			fmt.Fprintf(&b, "The driver could not find something in the new release (layout drift). It wrote %s.\n\n", codeList(run.Drift))
		}
		if len(run.Lines) > 0 {
			b.WriteString("```text\n" + strings.Join(run.Lines, "\n") + "\n```\n\n")
		}
		if len(run.Differences) > 0 {
			fmt.Fprintf(&b, "%d difference(s) from `%s/expected`, with the version moved:\n\n```text\n", len(run.Differences), run.Folder)
			for i, d := range run.Differences {
				if i == differencesCut {
					fmt.Fprintf(&b, "... and %d more\n", len(run.Differences)-differencesCut)
					break
				}
				b.WriteString(d.String() + "\n")
			}
			b.WriteString("```\n\n")
		} else if run.Records > 0 {
			b.WriteString("Every recorded check is as expected.\n\n")
		}
		if run.Matrix != "" {
			fmt.Fprintf(&b, "<details><summary>The matrix of %s in <code>%s</code></summary>\n\n", v.Move, run.Folder)
			matrix := run.Matrix
			if _, rest, ok := strings.Cut(matrix, "\n"); ok && strings.HasPrefix(matrix, "# ") {
				matrix = strings.TrimLeft(rest, "\n")
			}
			if len(matrix) > matrixCut {
				matrix = matrix[:strings.LastIndex(matrix[:matrixCut], "\n")+1] + "\n(cut here; the artifact holds the whole matrix)\n"
			}
			b.WriteString(matrix + "\n</details>\n")
		}
	}
	b.WriteString("\n## What to do\n\n")
	fmt.Fprintf(&b, "- After a layout drift, run %s with `DRIVE=calibrate` and repair `clients/%s/layout-%s.json` on this branch from the calibrate files (`docs/agents/clients.md`, \"Layout files\").\n", v.Move.Pin.Name, client, v.Move.New)
	b.WriteString("- A check that changed because the client changed is the news. Accept it with `clienttests verify -accept`, and say in this pull request why the measurement changed.\n")
	b.WriteString("- A check that changed because the harness misreads the new release is fixed in the harness, on this branch.\n\n")
	b.WriteString(checksNote + " A push to this branch by a person starts them.\n")
	return b.String()
}

// imageFolders are the image folders of those of folders that keep images.
func imageFolders(folders []string) []string {
	var kept []string
	for _, folder := range folders {
		if expected := filepath.Join(folder, "expected"); record.KeepsImages(expected) {
			kept = append(kept, filepath.ToSlash(record.ImagesFolder(expected)))
		}
	}
	return kept
}

// historyFolders are the history folders of those of folders that keep one.
func historyFolders(folders []string) []string {
	var kept []string
	for _, folder := range folders {
		if expected := filepath.Join(folder, "expected"); record.KeepsHistory(expected) {
			kept = append(kept, filepath.ToSlash(record.HistoryFolder(expected)))
		}
	}
	return kept
}

// codeList is names in code spans, separated by commas.
func codeList(names []string) string {
	quoted := make([]string, 0, len(names))
	for _, name := range names {
		quoted = append(quoted, "`"+name+"`")
	}
	return strings.Join(quoted, ", ")
}
