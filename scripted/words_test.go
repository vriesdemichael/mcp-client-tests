package scripted

import "testing"

var wordedLines = []Line{
	{Words: "Show me note 17", Script: `SCRIPT_show{"id":17}`, Answer: "Here is note 17.", Title: "Note 17"},
	{Words: "Show me note 1", Script: `SCRIPT_show{"id":1}`},
	{Words: `SCRIPT_show{"id":2}`, Script: `SCRIPT_show{"id":2}`},
	{Words: `SCRIPT_show{"id":3}`, Script: `SCRIPT_show{"id":3}`, Answer: "Here is note 3.", Title: "Note 3"},
}

func TestAMessageInWordsIsItsScript(t *testing.T) {
	t.Parallel()
	for said, want := range map[string]string{
		"Show me note 17":  `SCRIPT_show{"id":17}`,
		"Show me note 1":   `SCRIPT_show{"id":1}`,
		"Show menote  17 ": `SCRIPT_show{"id":17}`,
		"<current_datetime>now</current_datetime>\n\nShow me note 17":                        `SCRIPT_show{"id":17}`,
		"Show me note 17\n<turn-context>\n<current-time>now</current-time>\n</turn-context>": `SCRIPT_show{"id":17}`,
		`SCRIPT_show{"id":4}`:        `SCRIPT_show{"id":4}`,
		"Show me note 171":           "",
		"Title this: Show me note 1": "",
	} {
		if got := scriptOf(wordedLines, said); got != want {
			t.Errorf("the script of %q is %q, want %q", said, got, want)
		}
	}
}

func TestTheModelAnswersInTheScenariosWords(t *testing.T) {
	t.Parallel()
	model := &Model{Server: "bb", Lines: wordedLines}
	tools := []Tool{{Name: "bb-show"}}
	var asked Request
	call := model.decide(Turn{Said: "Show me note 17", Tools: tools}, []string{"Show me note 17"}, &asked)
	if call.Call != "bb-show" || call.Arguments != `{"id":17}` || asked.Said != "Show me note 17" || asked.Scripted() != `SCRIPT_show{"id":17}` || asked.EndsTurn {
		t.Errorf("answered %+v and kept %+v", call, asked)
	}
	for said, want := range map[string]string{
		"Show me note 17":     "Here is note 17.",
		"Show me note 1":      Done,
		`SCRIPT_show{"id":3}`: "Here is note 3.",
	} {
		var kept Request
		got := model.decide(Turn{AfterResult: true, LastCall: "bb-show", Tools: tools}, []string{said}, &kept)
		if got.Text != want || !kept.EndsTurn {
			t.Errorf("after the result of %q: answered %q, ends %v, want %q", said, got.Text, kept.EndsTurn, want)
		}
	}
}

func TestASideRequestGetsTheScenariosTitle(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		said       string
		structured bool
		want       string
	}{
		"in tags":                        {"Wrap the title in <title> tags. <description>Show me note 17</description>", false, "<title>Note 17</title>"},
		"as JSON":                        {"Fill the title field.\nUser prompt:\nShow me note 17", true, `{"description":"Note 17","title":"Note 17"}`},
		"as text":                        {"Give a title: Show me note 17", false, "Note 17"},
		"no title given":                 {"Give a title: Show me note 1", false, "Show me note 1"},
		"a script without a title":       {`Give a title: SCRIPT_show{"id":2}`, false, Untitled},
		"a script with a title":          {`Give a title: SCRIPT_show{"id":3}`, false, "Note 3"},
		"a suggestion":                   {"[SUGGESTION MODE: suggest what the person types next]", false, ""},
		"a message of no scenario":       {"Hello", false, OK},
		"a title that quotes no message": {"Give a title: something else", false, Untitled},
	} {
		if got := aside(wordedLines, c.said, c.structured); got != c.want {
			t.Errorf("%s: answered %q, want %q", name, got, c.want)
		}
	}
}

func TestAPromptOfTheServersEndsTheTurnAndCallsNothing(t *testing.T) {
	t.Parallel()
	lines := append([]Line{{Words: "Summarize the note", Prompt: true, Answer: "It is short."}}, wordedLines...)
	for name, c := range map[string]struct {
		said, want string
		ends       bool
	}{
		"after a client's command": {"<command-name>/s</command-name>\n<command-args>17</command-args>\n\nSummarize the note 17.", "It is short.", true},
		"before a client's block":  {"Summarize the note 17.\n<turn-context>\nnow\n</turn-context>", "It is short.", true},
		"quoted for a title":       {"Give a title: Summarize the note 17.", Untitled, false},
	} {
		model := &Model{Server: "bb", Lines: lines}
		var kept Request
		got := model.decide(Turn{Said: c.said, Tools: []Tool{{Name: "bb-show"}}}, []string{c.said}, &kept)
		if got.Text != c.want || got.Call != "" || kept.EndsTurn != c.ends {
			t.Errorf("%s: answered %+v, want %q", name, got, c.want)
		}
	}
}

func TestAMessageWithAResourceEndsTheTurnAndCallsNothing(t *testing.T) {
	t.Parallel()
	lines := append([]Line{{Words: "What does it say?", Attached: true, Answer: "It is short."}}, wordedLines...)
	for name, c := range map[string]struct {
		said, want string
		ends       bool
	}{
		"after the resource's address": {"@notes:note://17  What does it say?", "It is short.", true},
		"quoted for a title":           {"<session> @notes:note://17 What does it say? </session> Write the title.", Untitled, false},
	} {
		model := &Model{Server: "notes", Lines: lines}
		var kept Request
		got := model.decide(Turn{Said: c.said}, []string{c.said}, &kept)
		if got.Text != c.want && c.ends || got.Call != "" || kept.EndsTurn != c.ends {
			t.Errorf("%s: answered %+v, want %q", name, got, c.want)
		}
	}
}

func TestTheLogKeepsWhatAClientSaysAfterTheMessage(t *testing.T) {
	t.Parallel()
	model := &Model{Server: "notes"}
	post(t, model, "/v1/messages", map[string]any{"model": "m", "messages": []any{
		map[string]any{"role": "system", "content": "before"},
		map[string]any{"role": "user", "content": "@notes:note://17 What does it say?"},
		map[string]any{"role": "system", "content": "Full contents of resource: seven"},
	}})
	if got := model.Requests(); len(got) != 1 || got[0].Context != "Full contents of resource: seven" {
		t.Errorf("the log holds %+v", got)
	}
}
