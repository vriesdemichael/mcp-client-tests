package main

// The client versions the harness runs are pinned in a file of KEY=value
// lines (.github/tool-versions.env) with the checksums of their files: a
// client's <NAME>_VERSION, and its <NAME>_CHECKSUMS, one a file, in the order
// its publisher lists them (ADR-008). The image keeps the file, run passes
// the client's pin to the container, and fetch.go downloads that version from
// its publisher when the run starts, checked against the pinned checksums.
//
//	clienttests pins check  [-pins F]                  each pin's files, checked against the pinned checksums
//	clienttests pins latest [-pins F]                  each client's newest published version, as NAME=version
//	clienttests pins bump   [-pins F]                  moves the pins to those, with their checksums, printing "client NAME old new" a move
//	clienttests pins set    [-pins F] NAME=version...  moves the named pins, with their checksums, printing the same
//
// Where each publisher says what is newest, and what its file hashes to:
//
//   - VS Code: the update service, /api/releases/stable for the newest and
//     /api/versions/<version>/linux-x64/stable for the archive's URL and
//     SHA-256.
//   - Claude Desktop and the ChatGPT desktop app: each vendor's apt
//     repository, whose Packages index lists each .deb with its Version,
//     Filename and SHA256. Anthropic's lists past releases as well; OpenAI's
//     lists only the newest, so a ChatGPT pin is fetched from where the
//     repository's pool keeps it once a newer release replaces it.
//   - Claude Code: the npm registry, the package's dist-tags for the newest
//     ("latest") and each version's dist.integrity, for the package and for
//     the Linux x64 package that holds the binary.
//   - Goose: its releases on GitHub, through GitHub's API: the release that
//     GitHub names the latest, and each release's assets with the SHA-256
//     that GitHub gives for them. The .deb of a release is also at an
//     address that its version alone gives, so a pin is fetched from there,
//     against the pinned checksum, when the API does not answer, as when it
//     has answered an address too often without a token.
//
// A publisher that gives another checksum for a pinned version than the pin
// fails the fetch: the file changed since it was pinned. A version that is
// not the pin, as the drift check tries, is checked against the checksum its
// publisher gives. The image reads the Depends of the pinned .debs from the
// same indexes, so it holds what the clients load.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// defaultPins is where the harness keeps its pins, relative to the checkout.
const defaultPins = ".github/tool-versions.env"

// A clientPin is a variable that pins a client, and how its publisher answers.
type clientPin struct {
	// Variable is the pin's name in the file.
	Variable string
	// Client is the client's folder under clients/.
	Client string
	// Name is the client as people know it, for the list of client versions
	// in a release's note.
	Name string
	// Newest asks the publisher for its newest release.
	Newest func(ctx context.Context, get getter) (string, error)
	// Files asks the publisher for what it ships of a version, with checksums.
	Files func(ctx context.Context, get getter, version string) ([]published, error)
	// Depends asks the publisher what a version's package needs of the
	// system, as a Debian Depends field; nil for a publisher that does not say.
	Depends func(ctx context.Context, get getter, version string) (string, error)
	// Pool is where the publisher keeps a version's files when its index no
	// longer lists the version; nil for a publisher that lists every version.
	Pool func(version string) []string
}

// checksumsVariable is the name of the pin's checksums in the file:
// CLAUDE_CODE_CHECKSUMS for CLAUDE_CODE_VERSION.
func (p clientPin) checksumsVariable() string {
	return strings.TrimSuffix(p.Variable, "_VERSION") + "_CHECKSUMS"
}

// published is a file a publisher ships for a version, with the checksum it
// gives for it: "sha256:<hex>", or npm's "sha512-<base64>".
type published struct {
	URL      string
	Checksum string
}

// getter reads a publisher's answer at a URL.
type getter func(ctx context.Context, url string) ([]byte, error)

// The publishers' addresses.
const (
	vscodeUpdate        = "https://update.code.visualstudio.com"
	vscodeApt           = "https://packages.microsoft.com/repos/code/"
	claudeDesktopApt    = "https://downloads.claude.ai/claude-desktop/apt/stable/"
	chatgptApt          = "https://persistent.oaistatic.com/codex-app-prod/linux/deb/"
	aptAmd64Packages    = "dists/stable/main/binary-amd64/Packages"
	npmRegistry         = "https://registry.npmjs.org/"
	claudeCodePackage   = "@anthropic-ai/claude-code"
	claudeCodeLinuxX64  = "@anthropic-ai/claude-code-linux-x64"
	gooseReleases       = "https://api.github.com/repos/aaif-goose/goose/releases/"
	gooseDownloads      = "https://github.com/aaif-goose/goose/releases/download/"
	vscodeLinuxPlatform = "linux-x64"
)

// clientPins are the pins the harness knows, in the order it reports them.
var clientPins = []clientPin{
	// VS Code's files come from its update service; what they depend on, from
	// the .deb of the same release in Microsoft's apt repository.
	{Variable: "VSCODE_VERSION", Client: "vscode", Name: "VS Code", Newest: vscodeNewest, Files: vscodeFiles,
		Depends: aptDepends(vscodeApt, "code")},
	{Variable: "CLAUDE_DESKTOP_VERSION", Client: "claude-desktop", Name: "Claude Desktop",
		Newest: aptNewest(claudeDesktopApt, "claude-desktop"), Files: aptFiles(claudeDesktopApt, "claude-desktop"),
		Depends: aptDepends(claudeDesktopApt, "claude-desktop"), Pool: aptPool(claudeDesktopApt, "claude-desktop")},
	{Variable: "CHATGPT_DESKTOP_VERSION", Client: "codex", Name: "Codex (the ChatGPT desktop app)",
		Newest: aptNewest(chatgptApt, "chatgpt"), Files: aptFiles(chatgptApt, "chatgpt"),
		Depends: aptDepends(chatgptApt, "chatgpt"), Pool: aptPool(chatgptApt, "chatgpt")},
	{Variable: "CLAUDE_CODE_VERSION", Client: "claude-code", Name: "Claude Code's CLI", Newest: npmNewest, Files: npmFiles},
	// Goose's desktop app. What its .deb depends on is in the .deb alone.
	{Variable: "GOOSE_VERSION", Client: "goose", Name: "Goose", Newest: gooseNewest, Files: gooseFiles,
		Depends: gooseDepends, Pool: goosePool},
}

func runPins(args []string) error {
	usage := errors.New("usage: clienttests pins check|latest|bump|set [-pins F] [NAME=version...]")
	if len(args) == 0 {
		return usage
	}
	flags := flag.NewFlagSet("pins "+args[0], flag.ExitOnError)
	path := flags.String("pins", defaultPins, "the file of KEY=value pins")
	_ = flags.Parse(args[1:])
	content, err := os.ReadFile(*path)
	if err != nil {
		return err
	}
	pinned := parsePins(content)
	ctx := context.Background()
	switch args[0] {
	case "check":
		return checkPins(ctx, httpGet, pinned, os.Stdout)
	case "latest":
		newest, err := newestPins(ctx, httpGet, pinned)
		if err != nil {
			return err
		}
		for _, pin := range clientPins {
			if version, ok := newest[pin.Variable]; ok {
				fmt.Printf("%s=%s\n", pin.Variable, version)
			}
		}
		return nil
	case "bump":
		newest, err := newestPins(ctx, httpGet, pinned)
		if err != nil {
			return err
		}
		moves := map[string]string{}
		for name, version := range newest {
			switch compareVersions(version, pinned[name]) {
			case 1:
				moves[name] = version
			case -1:
				fmt.Fprintf(os.Stderr, "%s: the publisher's newest, %s, is older than the pin, %s; the pin stays\n", name, version, pinned[name])
			}
		}
		values, err := withChecksums(ctx, httpGet, moves)
		if err != nil {
			return err
		}
		return movePins(os.Stdout, *path, content, pinned, values)
	case "set":
		moves := map[string]string{}
		for _, arg := range flags.Args() {
			name, version, ok := strings.Cut(arg, "=")
			if !ok || !isClientPin(name) {
				return fmt.Errorf("%q is not NAME=version for a client pin", arg)
			}
			moves[name] = version
		}
		values, err := withChecksums(ctx, httpGet, moves)
		if err != nil {
			return err
		}
		return movePins(os.Stdout, *path, content, pinned, values)
	}
	return usage
}

// withChecksums is the moved pins with the checksums their publishers give
// for the new versions.
func withChecksums(ctx context.Context, get getter, moves map[string]string) (map[string]string, error) {
	values := map[string]string{}
	for _, pin := range clientPins {
		version, moved := moves[pin.Variable]
		if !moved {
			continue
		}
		files, err := pin.Files(ctx, get, version)
		if err != nil {
			return nil, fmt.Errorf("%s=%s: %w", pin.Variable, version, err)
		}
		checksums := make([]string, 0, len(files))
		for _, file := range files {
			checksums = append(checksums, file.Checksum)
		}
		values[pin.Variable] = version
		values[pin.checksumsVariable()] = strings.Join(checksums, " ")
	}
	return values, nil
}

// pinnedFiles are the files of a client's version with the checksums pinned
// with it. The publisher says where they are; one whose index no longer
// lists the version has them where its pool keeps them. A publisher that
// gives another checksum than the pin fails: the file changed since it was
// pinned. Without pinned checksums, as for a version that is not the pin,
// the publisher's are taken. fromPool says the pool was used.
func pinnedFiles(ctx context.Context, get getter, pin clientPin, version string, checksums []string) (files []published, fromPool bool, err error) {
	files, err = pin.Files(ctx, get, version)
	if len(checksums) == 0 {
		return files, false, err
	}
	if err != nil {
		if pin.Pool == nil {
			return nil, false, err
		}
		urls := pin.Pool(version)
		if len(urls) != len(checksums) {
			return nil, false, fmt.Errorf("%w; the pin has %d checksums for the pool's %d files", err, len(checksums), len(urls))
		}
		files = make([]published, 0, len(urls))
		for i, checksum := range checksums {
			files = append(files, published{URL: urls[i], Checksum: checksum})
		}
		return files, true, nil
	}
	if len(files) != len(checksums) {
		return nil, false, fmt.Errorf("the publisher ships %d files of %s, and the pin has %d checksums", len(files), version, len(checksums))
	}
	for i, pinned := range checksums {
		if file := files[i]; file.Checksum != pinned {
			return nil, false, fmt.Errorf("the publisher gives %s for %s, the pin %s: the file changed since it was pinned", file.Checksum, file.URL, pinned)
		}
	}
	return files, false, nil
}

// parsePins reads the KEY=value lines of a pins file; comments and blank
// lines are not pins.
func parsePins(content []byte) map[string]string {
	pins := map[string]string{}
	scanner := bufio.NewScanner(bytes.NewReader(content))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if name, value, ok := strings.Cut(line, "="); ok {
			pins[strings.TrimSpace(name)] = strings.TrimSpace(value)
		}
	}
	return pins
}

// knownPins are the client pins the file holds, in clientPins' order; a file
// that holds none is an error, since then every command would do nothing.
func knownPins(pinned map[string]string) ([]clientPin, error) {
	var found []clientPin
	for _, pin := range clientPins {
		if _, ok := pinned[pin.Variable]; ok {
			found = append(found, pin)
		}
	}
	if len(found) == 0 {
		return nil, errors.New("the pins file pins no client")
	}
	return found, nil
}

// checkPins prints, for each pin, the files of the pinned version with their
// checksums, and fails for a pin without checksums, or whose files its
// publisher no longer gives or gives with other checksums.
func checkPins(ctx context.Context, get getter, pinned map[string]string, out io.Writer) error {
	pins, err := knownPins(pinned)
	if err != nil {
		return err
	}
	var failed []error
	for _, pin := range pins {
		version := pinned[pin.Variable]
		fmt.Fprintf(out, "%s=%s\n", pin.Variable, version)
		checksums := strings.Fields(pinned[pin.checksumsVariable()])
		if len(checksums) == 0 {
			fmt.Fprintf(out, "  no %s\n", pin.checksumsVariable())
			failed = append(failed, fmt.Errorf("%s=%s has no %s; pins set writes them", pin.Variable, version, pin.checksumsVariable()))
			continue
		}
		files, fromPool, err := pinnedFiles(ctx, get, pin, version, checksums)
		if err != nil {
			fmt.Fprintf(out, "  not as pinned: %v\n", err)
			failed = append(failed, fmt.Errorf("%s=%s: %w", pin.Variable, version, err))
			continue
		}
		if fromPool {
			fmt.Fprintln(out, "  the index no longer lists it: from the pool, against the pinned checksums")
		}
		for _, file := range files {
			fmt.Fprintf(out, "  %s  %s\n", file.Checksum, file.URL)
		}
	}
	return errors.Join(failed...)
}

// newestPins asks each pin's publisher for its newest release.
func newestPins(ctx context.Context, get getter, pinned map[string]string) (map[string]string, error) {
	pins, err := knownPins(pinned)
	if err != nil {
		return nil, err
	}
	newest := map[string]string{}
	for _, pin := range pins {
		version, err := pin.Newest(ctx, get)
		if err != nil {
			return nil, fmt.Errorf("%s's newest release: %w", pin.Client, err)
		}
		if !validVersion.MatchString(version) {
			return nil, fmt.Errorf("%s's newest release is %q, which is not a version", pin.Client, version)
		}
		newest[pin.Variable] = version
	}
	return newest, nil
}

// movePins writes the moved pins to the file and prints each move to out as
// "client NAME old new", the line the drift workflow reads.
func movePins(out io.Writer, path string, content []byte, pinned map[string]string, moves map[string]string) error {
	updated, err := setPins(content, moves)
	if err != nil {
		return err
	}
	for _, pin := range clientPins {
		if version, ok := moves[pin.Variable]; ok && version != pinned[pin.Variable] {
			fmt.Fprintf(out, "%s %s %s %s\n", pin.Client, pin.Variable, pinned[pin.Variable], version)
		}
	}
	if bytes.Equal(updated, content) {
		return nil
	}
	return os.WriteFile(path, updated, 0o644) //nolint:gosec // a committed file everyone reads
}

func isClientPin(name string) bool {
	for _, pin := range clientPins {
		if pin.Variable == name {
			return true
		}
	}
	return false
}

// validChecksums is nil for one or more checksums a fetch can check,
// separated by spaces.
func validChecksums(value string) error {
	checksums := strings.Fields(value)
	if len(checksums) == 0 || strings.Join(checksums, " ") != value {
		return fmt.Errorf("%q is not checksums separated by spaces", value)
	}
	for _, checksum := range checksums {
		if _, _, err := checksumOf(checksum); err != nil {
			return err
		}
	}
	return nil
}

// validVersion is what a pin may be: the characters of Debian, semver and
// VS Code versions, so a value never carries anything a shell would read.
var validVersion = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+~:-]*$`)

// setPins rewrites the value of each named variable and leaves every other
// line as it was, with LF line endings. A name the file does not hold is an
// error: a pin is added by hand, with the comment that says what it is for.
func setPins(content []byte, values map[string]string) ([]byte, error) {
	lines := strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n")
	seen := map[string]bool{}
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		name, _, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		if version, wanted := values[name]; wanted {
			lines[i] = name + "=" + version
			seen[name] = true
		}
	}
	var failed []error
	for name, version := range values {
		if strings.HasSuffix(name, "_CHECKSUMS") {
			if err := validChecksums(version); err != nil {
				failed = append(failed, fmt.Errorf("%s: %w", name, err))
			}
		} else if !validVersion.MatchString(version) {
			failed = append(failed, fmt.Errorf("%s=%q is not a version", name, version))
		}
		if !seen[name] {
			failed = append(failed, fmt.Errorf("the pins file has no %s", name))
		}
	}
	if err := errors.Join(failed...); err != nil {
		return nil, err
	}
	return []byte(strings.Join(lines, "\n")), nil
}

// VS Code's update service.

func vscodeNewest(ctx context.Context, get getter) (string, error) {
	body, err := get(ctx, vscodeUpdate+"/api/releases/stable")
	if err != nil {
		return "", err
	}
	return parseVSCodeReleases(body)
}

// parseVSCodeReleases is the newest of the update service's list of stable
// releases, which it gives newest first.
func parseVSCodeReleases(body []byte) (string, error) {
	var versions []string
	if err := json.Unmarshal(body, &versions); err != nil {
		return "", fmt.Errorf("VS Code's releases: %w", err)
	}
	if len(versions) == 0 {
		return "", errors.New("VS Code's update service lists no release")
	}
	return versions[0], nil
}

func vscodeFiles(ctx context.Context, get getter, version string) ([]published, error) {
	body, err := get(ctx, fmt.Sprintf("%s/api/versions/%s/%s/stable", vscodeUpdate, version, vscodeLinuxPlatform))
	if err != nil {
		return nil, err
	}
	file, err := parseVSCodeBuild(body, version)
	if err != nil {
		return nil, err
	}
	return []published{file}, nil
}

// parseVSCodeBuild is the archive the update service gives for a version,
// with its SHA-256.
func parseVSCodeBuild(body []byte, version string) (published, error) {
	var build struct {
		URL            string `json:"url"`
		SHA256         string `json:"sha256hash"`
		ProductVersion string `json:"productVersion"`
	}
	if err := json.Unmarshal(body, &build); err != nil {
		return published{}, fmt.Errorf("VS Code %s: %w", version, err)
	}
	if build.ProductVersion != version {
		return published{}, fmt.Errorf("VS Code's update service answered %q for %s", build.ProductVersion, version)
	}
	if build.URL == "" || !isHex(build.SHA256, 64) {
		return published{}, fmt.Errorf("VS Code's update service gives no archive and SHA-256 for %s", version)
	}
	return published{URL: build.URL, Checksum: "sha256:" + strings.ToLower(build.SHA256)}, nil
}

// apt repositories.

// debPackage is a stanza of an apt Packages index.
type debPackage struct {
	Package, Version, Architecture, Filename, SHA256, Depends string
}

// parsePackages reads an apt Packages index: stanzas of "Field: value"
// lines, separated by blank lines, with continuation lines indented.
func parsePackages(body []byte) []debPackage {
	var packages []debPackage
	var current debPackage
	flush := func() {
		if current.Package != "" {
			packages = append(packages, current)
		}
		current = debPackage{}
	}
	scanner := bufio.NewScanner(bytes.NewReader(body))
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			continue
		}
		field, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch field {
		case "Package":
			current.Package = value
		case "Version":
			current.Version = value
		case "Architecture":
			current.Architecture = value
		case "Filename":
			current.Filename = value
		case "SHA256":
			current.SHA256 = value
		case "Depends":
			current.Depends = value
		}
	}
	flush()
	return packages
}

// newestPackage is the stanza of name with the highest version.
func newestPackage(packages []debPackage, name string) (debPackage, error) {
	var newest debPackage
	for _, p := range packages {
		if p.Package == name && (newest.Version == "" || compareVersions(p.Version, newest.Version) > 0) {
			newest = p
		}
	}
	if newest.Version == "" {
		return debPackage{}, fmt.Errorf("the index lists no %s", name)
	}
	return newest, nil
}

// packageFile is the .deb of name at version, with its SHA-256.
func packageFile(packages []debPackage, base, name, version string) (published, error) {
	var listed []string
	for _, p := range packages {
		if p.Package != name {
			continue
		}
		if p.Version == version {
			if p.Filename == "" || !isHex(p.SHA256, 64) {
				return published{}, fmt.Errorf("the index lists %s %s without a file and SHA256", name, version)
			}
			return published{URL: base + p.Filename, Checksum: "sha256:" + strings.ToLower(p.SHA256)}, nil
		}
		listed = append(listed, p.Version)
	}
	return published{}, fmt.Errorf("the index does not list %s %s; it lists %s", name, version, strings.Join(listed, ", "))
}

func aptNewest(base, name string) func(context.Context, getter) (string, error) {
	return func(ctx context.Context, get getter) (string, error) {
		body, err := get(ctx, base+aptAmd64Packages)
		if err != nil {
			return "", err
		}
		newest, err := newestPackage(parsePackages(body), name)
		if err != nil {
			return "", fmt.Errorf("%s: %w", base, err)
		}
		return newest.Version, nil
	}
}

func aptFiles(base, name string) func(context.Context, getter, string) ([]published, error) {
	return func(ctx context.Context, get getter, version string) ([]published, error) {
		body, err := get(ctx, base+aptAmd64Packages)
		if err != nil {
			return nil, err
		}
		file, err := packageFile(parsePackages(body), base, name, version)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", base, err)
		}
		return []published{file}, nil
	}
}

// aptPool is where an apt repository keeps name's .deb of a version, by
// Debian's pool layout, which both publishers here follow.
func aptPool(base, name string) func(string) []string {
	return func(version string) []string {
		return []string{base + "pool/main/" + name[:1] + "/" + name + "/" + name + "_" + version + "_amd64.deb"}
	}
}

// aptDepends is the Depends of name at version, or at the newest build of
// that version where the package's version adds one (VS Code's
// 1.149.0-1796167719). An index that no longer lists the version, as OpenAI's
// lists only the newest, gives the newest's, saying so on stderr, as the
// nearest it says of the pin, which is fetched from the pool.
func aptDepends(base, name string) func(context.Context, getter, string) (string, error) {
	return func(ctx context.Context, get getter, version string) (string, error) {
		body, err := get(ctx, base+aptAmd64Packages)
		if err != nil {
			return "", err
		}
		packages := parsePackages(body)
		var builds []debPackage
		for _, p := range packages {
			if _, upstream, _ := splitDebianVersion(p.Version); p.Package == name && (p.Version == version || upstream == version) {
				builds = append(builds, p)
			}
		}
		if build, err := newestPackage(builds, name); err == nil {
			return build.Depends, nil
		}
		newest, err := newestPackage(packages, name)
		if err != nil {
			return "", fmt.Errorf("%s: %w", base, err)
		}
		fmt.Fprintf(os.Stderr, "%s: the index does not list %s %s; giving the Depends of %s\n", base, name, version, newest.Version)
		return newest.Depends, nil
	}
}

// The npm registry.

func npmNewest(ctx context.Context, get getter) (string, error) {
	body, err := get(ctx, npmRegistry+"-/package/"+claudeCodePackage+"/dist-tags")
	if err != nil {
		return "", err
	}
	return parseDistTags(body)
}

// parseDistTags is the version the registry's "latest" tag names, what
// `npm install` without a version installs.
func parseDistTags(body []byte) (string, error) {
	var tags map[string]string
	if err := json.Unmarshal(body, &tags); err != nil {
		return "", fmt.Errorf("npm's dist-tags: %w", err)
	}
	if tags["latest"] == "" {
		return "", errors.New("npm's dist-tags name no latest")
	}
	return tags["latest"], nil
}

// npmVersion is what the registry says of a package's version.
type npmVersion struct {
	Name                 string            `json:"name"`
	Version              string            `json:"version"`
	OptionalDependencies map[string]string `json:"optionalDependencies"`
	Dist                 struct {
		Tarball   string `json:"tarball"`
		Integrity string `json:"integrity"`
	} `json:"dist"`
}

// parseNPMVersion reads the registry's document of a package's version, and
// its tarball and integrity.
func parseNPMVersion(body []byte, name, version string) (npmVersion, published, error) {
	var v npmVersion
	if err := json.Unmarshal(body, &v); err != nil {
		return v, published{}, fmt.Errorf("%s@%s: %w", name, version, err)
	}
	if v.Name != name || v.Version != version {
		return v, published{}, fmt.Errorf("the registry answered %s@%s for %s@%s", v.Name, v.Version, name, version)
	}
	if v.Dist.Tarball == "" || !strings.HasPrefix(v.Dist.Integrity, "sha512-") {
		return v, published{}, fmt.Errorf("the registry gives no tarball and sha512 integrity for %s@%s", name, version)
	}
	return v, published{URL: v.Dist.Tarball, Checksum: v.Dist.Integrity}, nil
}

func npmFiles(ctx context.Context, get getter, version string) ([]published, error) {
	body, err := get(ctx, npmRegistry+claudeCodePackage+"/"+version)
	if err != nil {
		return nil, err
	}
	wrapper, file, err := parseNPMVersion(body, claudeCodePackage, version)
	if err != nil {
		return nil, err
	}
	// The package installs the binary from the platform's own package, which
	// it names, at its own version, as an optional dependency.
	platformVersion := wrapper.OptionalDependencies[claudeCodeLinuxX64]
	if platformVersion == "" {
		return nil, fmt.Errorf("%s@%s names no %s", claudeCodePackage, version, claudeCodeLinuxX64)
	}
	body, err = get(ctx, npmRegistry+claudeCodeLinuxX64+"/"+platformVersion)
	if err != nil {
		return nil, err
	}
	_, platform, err := parseNPMVersion(body, claudeCodeLinuxX64, platformVersion)
	if err != nil {
		return nil, err
	}
	return []published{file, platform}, nil
}

// Goose's releases on GitHub.

// gooseRelease is what GitHub's API says of a release.
type gooseRelease struct {
	Tag    string `json:"tag_name"`
	Assets []struct {
		Name   string `json:"name"`
		URL    string `json:"browser_download_url"`
		Digest string `json:"digest"`
	} `json:"assets"`
}

// gooseDeb is the name of the desktop app's .deb for amd64 in a release.
func gooseDeb(version string) string { return "goose_" + version + "_amd64.deb" }

func gooseNewest(ctx context.Context, get getter) (string, error) {
	body, err := get(ctx, gooseReleases+"latest")
	if err != nil {
		return "", err
	}
	var release gooseRelease
	if err := json.Unmarshal(body, &release); err != nil {
		return "", fmt.Errorf("the latest release of Goose: %w", err)
	}
	version, ok := strings.CutPrefix(release.Tag, "v")
	if !ok || version == "" {
		return "", fmt.Errorf("the latest release of Goose has the tag %q, which is not v and a version", release.Tag)
	}
	return version, nil
}

func gooseFiles(ctx context.Context, get getter, version string) ([]published, error) {
	body, err := get(ctx, gooseReleases+"tags/v"+version)
	if err != nil {
		return nil, err
	}
	file, err := parseGooseRelease(body, version)
	if err != nil {
		return nil, err
	}
	return []published{file}, nil
}

// parseGooseRelease is the desktop app's .deb among a release's assets, with
// the SHA-256 that GitHub gives for it.
func parseGooseRelease(body []byte, version string) (published, error) {
	var release gooseRelease
	if err := json.Unmarshal(body, &release); err != nil {
		return published{}, fmt.Errorf("the release of Goose %s: %w", version, err)
	}
	if release.Tag != "v"+version {
		return published{}, fmt.Errorf("GitHub answered the release %q for Goose %s", release.Tag, version)
	}
	for _, asset := range release.Assets {
		if asset.Name != gooseDeb(version) {
			continue
		}
		digits, ok := strings.CutPrefix(asset.Digest, "sha256:")
		if asset.URL == "" || !ok || !isHex(digits, 64) {
			return published{}, fmt.Errorf("GitHub gives no address and SHA-256 for %s", asset.Name)
		}
		return published{URL: asset.URL, Checksum: "sha256:" + strings.ToLower(digits)}, nil
	}
	return published{}, fmt.Errorf("the release %s has no %s", release.Tag, gooseDeb(version))
}

// goosePool is where GitHub keeps a release's .deb, by its version alone.
func goosePool(version string) []string {
	return []string{gooseDownloads + "v" + version + "/" + gooseDeb(version)}
}

// gooseDepends is the Depends of the .deb of a version. No index gives it,
// so it is read from the .deb: get gives the start of the file, which holds
// the package's control fields before its files, and dpkg-deb reads them.
func gooseDepends(ctx context.Context, get getter, version string) (string, error) {
	head, err := get(ctx, goosePool(version)[0])
	if err != nil {
		return "", err
	}
	return debDepends(head)
}

// debDepends is the Depends field of a .deb, which dpkg-deb reads from the
// start of the file.
func debDepends(head []byte) (string, error) {
	file, err := os.CreateTemp("", "clienttests-*.deb")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	_, err = file.Write(head)
	if err := errors.Join(err, file.Close()); err != nil {
		return "", err
	}
	out, err := exec.Command("dpkg-deb", "-f", file.Name(), "Depends").Output() //nolint:gosec // a temporary file of this function's own
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return "", fmt.Errorf("dpkg-deb -f: %w: %s", err, bytes.TrimSpace(exit.Stderr))
		}
		return "", fmt.Errorf("dpkg-deb -f: %w", err)
	}
	depends := strings.TrimSpace(string(out))
	if depends == "" {
		return "", errors.New("the .deb names no Depends")
	}
	return depends, nil
}

// Versions.

// compareVersions orders two versions as dpkg does, which orders the dotted
// numbers every publisher here uses as people read them (1.149.0 before
// 1.150.0, 18.19841.1 before 18.35363.2): -1, 0 or 1.
func compareVersions(a, b string) int {
	epochA, upstreamA, revisionA := splitDebianVersion(a)
	epochB, upstreamB, revisionB := splitDebianVersion(b)
	if epochA != epochB {
		return sign(epochA - epochB)
	}
	if c := compareFragment(upstreamA, upstreamB); c != 0 {
		return c
	}
	return compareFragment(revisionA, revisionB)
}

func splitDebianVersion(v string) (epoch int, upstream, revision string) {
	if before, after, ok := strings.Cut(v, ":"); ok {
		epoch, _ = strconv.Atoi(before)
		v = after
	}
	if i := strings.LastIndexByte(v, '-'); i >= 0 {
		return epoch, v[:i], v[i+1:]
	}
	return epoch, v, ""
}

// compareFragment is dpkg's verrevcmp: runs of non-digits compare by
// character, letters before other characters and '~' before everything, even
// the end; runs of digits compare as numbers.
func compareFragment(a, b string) int {
	at := func(s string, i int) byte {
		if i < len(s) {
			return s[i]
		}
		return 0
	}
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		for (i < len(a) && !isDigit(a[i])) || (j < len(b) && !isDigit(b[j])) {
			if ca, cb := charOrder(at(a, i)), charOrder(at(b, j)); ca != cb {
				return sign(ca - cb)
			}
			i++
			j++
		}
		for i < len(a) && a[i] == '0' {
			i++
		}
		for j < len(b) && b[j] == '0' {
			j++
		}
		firstDiff := 0
		for i < len(a) && j < len(b) && isDigit(a[i]) && isDigit(b[j]) {
			if firstDiff == 0 {
				firstDiff = int(a[i]) - int(b[j])
			}
			i++
			j++
		}
		if i < len(a) && isDigit(a[i]) {
			return 1
		}
		if j < len(b) && isDigit(b[j]) {
			return -1
		}
		if firstDiff != 0 {
			return sign(firstDiff)
		}
	}
	return 0
}

func charOrder(c byte) int {
	switch {
	case isDigit(c), c == 0:
		return 0
	case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z':
		return int(c)
	case c == '~':
		return -1
	}
	return int(c) + 256
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}

func isHex(s string, length int) bool {
	if len(s) != length {
		return false
	}
	for i := range len(s) {
		if c := s[i] | 0x20; !isDigit(s[i]) && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// Reading the publishers.

var pinsHTTP = &http.Client{Timeout: time.Minute}

// httpGet reads a publisher's answer, refusing anything but 200 and more than
// a few megabytes: every answer here is an index or a small document.
func httpGet(ctx context.Context, url string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "clienttests")
	response, err := pinsHTTP.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", url, response.Status)
	}
	return io.ReadAll(io.LimitReader(response.Body, 16<<20))
}

// clientPinOf is the pin of a client, by its folder under clients/.
func clientPinOf(client string) (clientPin, bool) {
	for _, pin := range clientPins {
		if pin.Client == client {
			return pin, true
		}
	}
	return clientPin{}, false
}
