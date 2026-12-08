package main

// check reads a consumer folder the way a run would, without starting
// anything, and says what is wrong in it: the scenarios, the server's entry
// and the expected files. A mistake in them would otherwise surface minutes
// into a run, after a client has been downloaded and started.
//
//	clienttests check [folder]

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vriesdemichael/mcp-client-tests/record"
)

func runCheck(args []string) error {
	flags := flag.NewFlagSet("check", flag.ExitOnError)
	_ = flags.Parse(args)
	folder := "."
	if flags.NArg() > 0 {
		folder = flags.Arg(0)
	}
	problems := checkFolder(folder, os.Stdout)
	if len(problems) == 0 {
		fmt.Println("The folder is ready to run.")
		return nil
	}
	fmt.Printf("%d problem(s):\n- %s\n", len(problems), strings.Join(problems, "\n- "))
	return fmt.Errorf("%s is not ready to run", folder)
}

// checkFolder checks each file of a consumer folder, writes what it found in
// each that is fine to out, and returns the problems.
func checkFolder(folder string, out io.Writer) []string {
	var problems []string

	configPath := filepath.Join(folder, "clienttests.json")
	config, err := record.LoadConfig(configPath)
	var configErr *record.ConfigError
	switch {
	case errors.As(err, &configErr):
		for _, problem := range configErr.Problems {
			problems = append(problems, "clienttests.json: "+problem)
		}
	case err != nil:
		problems = append(problems, "clienttests.json: "+err.Error())
	default:
		steps := 0
		for _, scenario := range config.Scenarios {
			steps += len(scenario.Steps)
		}
		_, _ = fmt.Fprintf(out, "clienttests.json: server %s, %d scenario(s), %d step(s)\n", config.Server, len(config.Scenarios), steps)
	}

	name, server, err := loadMCPServer(filepath.Join(folder, "mcp.json"))
	switch {
	case errors.Is(err, os.ErrNotExist):
		problems = append(problems, "mcp.json: missing. It says how to start your server: a command for stdio, or a url for HTTP.")
	case err != nil:
		problems = append(problems, "mcp.json: "+strings.TrimPrefix(err.Error(), filepath.Join(folder, "mcp.json")+": "))
	case server.Command == "" && server.URL == "":
		problems = append(problems, fmt.Sprintf("mcp.json: the entry %s has neither a command nor a url.", name))
	case server.URL != "":
		_, _ = fmt.Fprintf(out, "mcp.json: %s at %s\n", name, server.URL)
	default:
		_, _ = fmt.Fprintf(out, "mcp.json: %s, started with %s\n", name, server.Command)
	}

	if _, err := os.Stat(filepath.Join(folder, "compose.yaml")); err != nil {
		problems = append(problems, "compose.yaml: missing. It gives the image that your server runs in, as a service named server.")
	}

	expected, found := checkExpected(filepath.Join(folder, "expected"))
	problems = append(problems, expected...)
	if len(expected) == 0 {
		if len(found) == 0 {
			_, _ = fmt.Fprintln(out, "expected/: no expected files yet, so a run fails until you accept its results")
		} else {
			_, _ = fmt.Fprintf(out, "expected/: %s\n", strings.Join(found, ", "))
		}
	}
	return problems
}

// checkExpected reads each expected file in dir, and returns the problems and
// the client surfaces it found.
func checkExpected(dir string) ([]string, []string) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return []string{"expected/: missing. Make the folder, empty at first: it holds the results you accept."}, nil
	}
	if err != nil {
		return []string{"expected/: " + err.Error()}, nil
	}
	var problems, found []string
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		where := "expected/" + entry.Name()
		content, err := os.ReadFile(filepath.Join(dir, entry.Name())) //nolint:gosec // the consumer's own file
		if err != nil {
			problems = append(problems, where+": "+err.Error())
			continue
		}
		var file record.Expected
		if err := json.Unmarshal(content, &file); err != nil {
			problems = append(problems, where+": not an expected file: "+err.Error())
			continue
		}
		if _, known := clients[file.Client]; !known {
			names := make([]string, 0, len(clients))
			for name := range clients {
				names = append(names, name)
			}
			slices.Sort(names)
			problems = append(problems, fmt.Sprintf("%s: the client %q is not one the harness runs (%s).", where, file.Client, strings.Join(names, ", ")))
			continue
		}
		if want := record.ExpectedName(file.Client, file.Surface); entry.Name() != want {
			problems = append(problems, fmt.Sprintf("%s: it holds %s (%s), whose file is named %s, so a run never reads it.", where, file.Client, file.Surface, want))
			continue
		}
		found = append(found, strings.TrimSuffix(entry.Name(), ".json"))
	}
	return problems, found
}
