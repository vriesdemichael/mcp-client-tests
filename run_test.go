package main

import (
	"strings"
	"testing"

	"github.com/vriesdemichael/bitbucket-data-center-cli/tools/clienttests/record"
)

func TestFillPutsEachValueInPlace(t *testing.T) {
	t.Parallel()
	config := record.Config{Server: "mattermost", Scenarios: []record.Scenario{{
		Name:     "thread",
		Messages: []string{`SCRIPT_show{"post_id":"${ROOT_POST_ID}"}`},
		Expect:   []record.Expectation{{Label: "root", Path: "root_id", Equals: "${ROOT_POST_ID}"}},
	}}}
	filled, err := fill(config, map[string]string{"ROOT_POST_ID": "k3x9q"})
	if err != nil {
		t.Fatal(err)
	}
	if got := filled.Scenarios[0].Messages[0]; got != `SCRIPT_show{"post_id":"k3x9q"}` {
		t.Errorf("message %q", got)
	}
	if got := filled.Scenarios[0].Expect[0].Equals; got != "k3x9q" {
		t.Errorf("expectation %v", got)
	}
	if _, err := fill(config, map[string]string{"ROOT_POST_ID": `abc"1`}); err == nil {
		t.Error("a value with a quote was put in place")
	}
	if _, err := fill(config, nil); err == nil || !strings.Contains(err.Error(), "${ROOT_POST_ID}") {
		t.Errorf("an unfilled variable gave %v", err)
	}
}
