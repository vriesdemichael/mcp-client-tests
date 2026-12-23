// Package record turns what a client run left behind into a record of checks:
// the scripted model's log (what the model was offered and given), the tap's
// log (what the server was asked and answered, a view's own calls included)
// and the driver's account (which scenario ran when). The matrix is made of
// these records.
package record

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/vriesdemichael/mcp-client-tests/scripted"
)

// Config is what a server's repository gives the harness: how to start the
// server, and the scenarios to run in each client.
type Config struct {
	// Schema is the JSON Schema an editor checks the file against; the
	// harness reads nothing from it.
	Schema string `json:"$schema,omitempty"`
	// Server is the name clients are given for the server; tools reach the
	// model as mcp__<server>__<tool> and the like.
	Server string `json:"server"`
	// Args start the server, after its binary.
	Args []string `json:"args,omitempty"`
	// Scenarios run in order, each in a conversation of its own.
	Scenarios []Scenario `json:"scenarios"`
	// PageReport names the tool whose result carries a view's own report of
	// its host, under structuredContent.page_report, as bb's diagnose and
	// mm-mcp's check_views do. Empty for none.
	PageReport string `json:"page_report,omitempty"`
}

// Scenario is one conversation: its steps, or, the short form, the person's
// messages, each a script.
type Scenario struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	// Steps are done one after the other, each finished before the next. A
	// config gives steps or messages; LoadConfig fills in each from the other.
	Steps []Step `json:"steps,omitempty"`
	// Messages are the steps' says, in order, sent one after the other, each
	// answered before the next.
	Messages []string `json:"messages,omitempty"`
	// Needs names what the scenario needs besides the server, such as a
	// Bitbucket with data; a run without it skips the scenario and says so.
	Needs []string `json:"needs,omitempty"`
	// Expect holds what the last call's structuredContent must hold.
	Expect []Expectation `json:"expect,omitempty"`
	// ExpectError, when given, says when the last call is right to answer
	// with an error.
	ExpectError *ExpectedError `json:"expect_error,omitempty"`
	// ExpectViewText holds text the views must show once the scenario is
	// done, such as what a press opened. A driver that reads views waits for
	// it before it reads them.
	ExpectViewText []string `json:"expect_view_text,omitempty"`
	// AwaitViewCall, when set, is a call the view makes once it has done its
	// work, such as handing on its report: after each message but the last,
	// the driver waits for it before it sends the next.
	AwaitViewCall *ViewCall `json:"await_view_call,omitempty"`
	// ClientTool is true when the scripted tool is the client's own, not the
	// server's, such as Claude's read_widget_context: the server sees no call,
	// and the record keeps what the model got back.
	ClientTool bool `json:"client_tool,omitempty"`
	// ViewPicture and WindowPicture, when given, name pictures of the
	// scenario that a consumer folder keeps when it keeps images
	// (record.KeptPictures): the image of its last view, and the screenshot
	// of the client's window when it ends.
	ViewPicture   string `json:"view_picture,omitempty"`
	WindowPicture string `json:"window_picture,omitempty"`
	// ConversationTitle, when given, is the title that the scripted model
	// gives the scenario's conversation when the client asks for one.
	ConversationTitle string `json:"conversation_title,omitempty"`
}

// Step is one thing the person does: have the model call a tool, say a
// message, run a prompt of the server's, attach a resource of the server's to a
// message, press a button in a view, or wait for a call the view makes. Exactly one is set.
type Step struct {
	// Call has the scripted model call a tool. LoadConfig writes what the
	// driver types for it in Say: the call's own say, or else the script a
	// say step would give. It keeps a call that gives a say or an answer,
	// because the scripted model reads them from it, and one that gives a
	// question, because the drivers do.
	Call *Call `json:"call,omitempty"`
	// Say is a message, a script, answered before the next step.
	Say string `json:"say,omitempty"`
	// Prompt runs a prompt of the server's, as a person does in the client.
	Prompt *Prompt `json:"prompt,omitempty"`
	// Attach sends a message with a resource of the server's attached to it.
	Attach *Attach `json:"attach,omitempty"`
	// Press presses a button inside a view.
	Press *Press `json:"press,omitempty"`
	// AwaitViewCall waits for a call the view makes, such as its report.
	AwaitViewCall *ViewCall `json:"await_view_call,omitempty"`
}

// Call is a tool the scripted model calls, with its arguments.
type Call struct {
	// Tool is the server's tool name, without a client's prefix, or
	// alternatives as a|b.
	Tool string `json:"tool"`
	// Arguments are the call's arguments, a JSON object; none gives {}.
	Arguments json.RawMessage `json:"arguments,omitempty"`
	// Say, when given, is what the driver types in place of the script: the
	// scripted model finds the call by it.
	Say string `json:"say,omitempty"`
	// Answer, when given, is what the model answers after the tool's result,
	// in place of Done.
	Answer string `json:"answer,omitempty"`
	// Question, when given, is what the person answers when the server asks a
	// question during the call.
	Question *Question `json:"question,omitempty"`
}

// worded reports whether the call gives more than its script: words of its
// own, or the answer to a question.
func (c Call) worded() bool { return c.Say != "" || c.Answer != "" || c.Question != nil }

// filled reports whether s is a call that LoadConfig has written the say of,
// as the driver's config has it.
func (s Step) filled() bool {
	if s.Call == nil || s.Say == "" || !s.Call.worded() {
		return false
	}
	if s.Call.Say != "" {
		return s.Say == s.Call.Say
	}
	tool, _, ok := scripted.Parse(s.Say)
	return ok && tool == s.Call.Tool
}

// Lines are the messages that the scenarios say, for the scripted model. It
// expects a config that LoadConfig read.
func (c Config) Lines() []scripted.Line {
	var out []scripted.Line
	for _, scenario := range c.Scenarios {
		for _, step := range scenario.Steps {
			if step.Prompt != nil {
				out = append(out, scripted.Line{Words: step.Prompt.Text, Prompt: true, Answer: step.Prompt.Answer, Title: scenario.ConversationTitle})
			}
			if step.Attach != nil {
				out = append(out, scripted.Line{Words: step.Attach.Say, Attached: true, Answer: step.Attach.Answer, Title: scenario.ConversationTitle})
			}
			if step.Say == "" {
				continue
			}
			line := scripted.Line{Words: step.Say, Script: step.Say, Title: scenario.ConversationTitle}
			if step.Call != nil {
				line.Answer = step.Call.Answer
				if step.Call.Say != "" {
					// A call that problems found nothing wrong with has a script.
					line.Script, _ = step.Call.script()
				}
			}
			out = append(out, line)
		}
	}
	return out
}

// script is the message that makes the scripted model make the call. It is
// the form without a space around the tool's name, so that nothing a
// client's typing does to spaces can split the tool from its arguments.
func (c Call) script() (string, error) {
	arguments := []byte("{}")
	if len(c.Arguments) > 0 {
		var compact bytes.Buffer
		if err := json.Compact(&compact, c.Arguments); err != nil {
			return "", err
		}
		arguments = compact.Bytes()
	}
	return "SCRIPT_" + c.Tool + string(arguments), nil
}

// Press is a press inside a view: the button by its visible text, in the view
// that shows ViewText when several are drawn.
type Press struct {
	Button   string `json:"button"`
	ViewText string `json:"view_text,omitempty"`
	// Picture, when given, names a picture of the client's whole window that
	// the driver takes once the press has had its effect:
	// <scenario>-<surface>.picture-<name>.png.
	Picture string `json:"picture,omitempty"`
	// Link, when given, says that the press opens a link, and what the
	// driver chooses when the client asks the person about it first: LinkOpen
	// or LinkCancel.
	Link string `json:"link,omitempty"`
}

// ViewCall is a tool a view calls, with an argument that marks the call.
type ViewCall struct {
	Tool     string `json:"tool"`
	Argument string `json:"argument,omitempty"`
}

// Expectation is one value in a result's structuredContent.
type Expectation struct {
	Label  string `json:"label"`
	Path   string `json:"path"`
	Equals any    `json:"equals"`
	// WithoutViews, when given, is the value expected instead in a client
	// that draws no views, such as show's shown: false.
	WithoutViews *any `json:"without_views,omitempty"`
}

// lastTool is the tool the scenario's last message calls.
func (s Scenario) lastTool() string {
	for i := len(s.Messages) - 1; i >= 0; i-- {
		if tool, _, ok := scripted.Parse(s.Messages[i]); ok {
			return tool
		}
	}
	return ""
}

// presses reports whether the scenario presses inside a view.
func (s Scenario) presses() bool {
	for _, step := range s.Steps {
		if step.Press != nil {
			return true
		}
	}
	return false
}

// Tool is the tool a scenario's first message calls.
func (s Scenario) Tool() string {
	for _, message := range s.Messages {
		if tool, _, ok := scripted.Parse(message); ok {
			return tool
		}
	}
	return ""
}

// normalize writes each call step as the say it stands for, then fills in
// steps from messages, or messages from steps. Steps made from messages wait
// for AwaitViewCall after each message but the last. It expects a scenario
// that problems found nothing wrong with.
func (s *Scenario) normalize() error {
	for i, step := range s.Steps {
		if step.Call == nil {
			continue
		}
		script, err := step.Call.script()
		if err != nil {
			return fmt.Errorf("scenario %s, step %d: %w", s.Name, i+1, err)
		}
		if step.filled() {
			continue
		}
		s.Steps[i] = Step{Say: script}
		if step.Call.worded() {
			s.Steps[i].Call = step.Call
			if step.Call.Say != "" {
				s.Steps[i].Say = step.Call.Say
			}
		}
	}
	switch {
	case len(s.Steps) == 0:
		for i, message := range s.Messages {
			s.Steps = append(s.Steps, Step{Say: message})
			if s.AwaitViewCall != nil && i < len(s.Messages)-1 {
				s.Steps = append(s.Steps, Step{AwaitViewCall: s.AwaitViewCall})
			}
		}
	case len(s.Messages) == 0:
		for _, step := range s.Steps {
			if step.Say != "" {
				script := step.Say
				if step.Call != nil {
					var err error
					if script, err = step.Call.script(); err != nil {
						return fmt.Errorf("scenario %s: %w", s.Name, err)
					}
				}
				s.Messages = append(s.Messages, script)
			}
			if step.AwaitViewCall != nil && s.AwaitViewCall == nil {
				s.AwaitViewCall = step.AwaitViewCall
			}
		}
	}
	return nil
}

// LoadConfig reads a config file and checks it. Every problem it finds is an
// error before any client starts, because a field the harness does not know
// or a script the model cannot read would otherwise make a scenario do
// something else than its author meant, and say so only minutes later.
func LoadConfig(path string) (Config, error) {
	content, err := os.ReadFile(path) //nolint:gosec // a path the person gives
	if err != nil {
		return Config{}, err
	}
	config, problems := ParseConfig(content)
	if len(problems) > 0 {
		return Config{}, &ConfigError{Path: path, Problems: problems}
	}
	return config, nil
}

// ConfigError lists what is wrong in a config file, each with where it is.
type ConfigError struct {
	Path     string
	Problems []string
}

func (e *ConfigError) Error() string {
	if len(e.Problems) == 1 {
		return e.Path + ": " + e.Problems[0]
	}
	return fmt.Sprintf("%s has %d problems:\n- %s", e.Path, len(e.Problems), strings.Join(e.Problems, "\n- "))
}

// ParseConfig reads a config and checks it. It returns the config ready to
// run, with each call step written as a say and steps and messages filled
// in from each other, or the problems it found.
func ParseConfig(content []byte) (Config, []string) {
	var raw any
	if err := json.Unmarshal(content, &raw); err != nil {
		return Config{}, []string{"not JSON: " + err.Error()}
	}
	problems := unknownFields(raw, reflect.TypeFor[Config](), "")
	var config Config
	if err := json.Unmarshal(content, &config); err != nil {
		// A value of the wrong type, such as a number for a name.
		return Config{}, append(problems, err.Error())
	}
	problems = append(problems, config.problems()...)
	if len(problems) > 0 {
		return Config{}, problems
	}
	for i := range config.Scenarios {
		if err := config.Scenarios[i].normalize(); err != nil {
			return Config{}, []string{err.Error()}
		}
	}
	return config, nil
}

var (
	// serverName is a name that clients keep as it is in a tool's prefix.
	serverName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	// scenarioName is a name that can start a check's id and a file's name.
	scenarioName = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	// pictureName is a name that ends a picture's file name.
	pictureName = regexp.MustCompile(`^[a-z0-9_]+$`)
	// toolName is what a script's tool may be: names, or alternatives a|b.
	toolName = regexp.MustCompile(`^[\w.|-]+$`)
	// variable is a ${NAME} that the run fills in before a scenario runs.
	variable = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z0-9_]*\}`)
)

// problems are what is wrong in a config as its author wrote it, each with
// where it is, in words for the author.
func (c Config) problems() []string {
	var out []string
	switch {
	case c.Server == "":
		out = append(out, "server: missing. Give the name that clients use for your server, such as notes.")
	case !serverName.MatchString(c.Server):
		out = append(out, fmt.Sprintf("server: %q has capitals, spaces or dots, which clients rewrite in tool names, so the scripted model cannot find your tools. Use lowercase letters, digits, - and _, such as notes.", c.Server))
	}
	if len(c.Scenarios) == 0 {
		out = append(out, "scenarios: none. A config needs at least one scenario.")
	}
	seen := map[string]int{}
	calls := map[string]bool{}
	// The names of the pictures a folder keeps: a press's, kept from the
	// scenario that reports, and a scenario's own, which must differ from
	// those and from each other, because each is a file of its own.
	pressed := map[string]bool{}
	for _, s := range c.Scenarios {
		for _, step := range s.Steps {
			if step.Press != nil && step.Press.Picture != "" {
				pressed[step.Press.Picture] = true
			}
		}
	}
	kept := map[string]string{}
	for i, s := range c.Scenarios {
		where := fmt.Sprintf("scenario %d", i+1)
		if s.Name != "" {
			where += " (" + s.Name + ")"
		}
		out = append(out, s.problems(where)...)
		if s.Name != "" {
			if first, ok := seen[s.Name]; ok {
				out = append(out, fmt.Sprintf("%s: the name is also scenario %d's. Each scenario needs a name of its own, because the name starts its checks' ids and its files' names.", where, first+1))
			} else {
				seen[s.Name] = i
			}
		}
		for _, tool := range s.scriptedTools() {
			calls[tool] = true
		}
		for _, field := range []struct{ name, value string }{{"view_picture", s.ViewPicture}, {"window_picture", s.WindowPicture}} {
			if problem := keptPictureProblem(field.value, pressed, kept, where+", "+field.name); problem != "" {
				out = append(out, where+": "+field.name+": "+problem)
			}
		}
	}
	out = append(out, c.wordsProblems()...)
	if c.PageReport != "" && !calls[c.PageReport] {
		out = append(out, fmt.Sprintf("page_report: no scenario calls %s, so no view reports on its host and the record has no host rows.", c.PageReport))
	}
	return out
}

// problems are what is wrong in one scenario; where names it.
func (s Scenario) problems(where string) []string {
	var out []string
	add := func(format string, args ...any) {
		out = append(out, where+": "+fmt.Sprintf(format, args...))
	}
	switch {
	case s.Name == "":
		add("name: missing. Give the scenario a name, such as show_note.")
	case !scenarioName.MatchString(s.Name):
		add("name: %q holds characters other than letters, digits and _. The name starts the scenario's check ids and names its files, such as %s-chat.png.", s.Name, s.Name)
	}
	if s.Title == "" {
		add("title: missing. Give the heading that the matrix shows above the scenario's checks.")
	}
	switch {
	case len(s.Steps) == 0 && len(s.Messages) == 0:
		add("no steps. Give steps, such as a call step, or messages.")
	case len(s.Steps) > 0 && len(s.Messages) > 0:
		// A config that LoadConfig filled in, as a run writes it for the
		// driver, gives both, with the messages the steps' scripts.
		var says []Step
		for _, step := range s.Steps {
			if step.Say != "" {
				says = append(says, step)
			}
		}
		if !slices.EqualFunc(says, s.Messages, func(step Step, message string) bool {
			if step.Call == nil {
				return step.Say == message
			}
			tool, _, ok := scripted.Parse(message)
			return ok && tool == step.Call.Tool
		}) {
			add("gives both steps and messages. Give one of the two.")
		}
	}
	for i, message := range s.Messages {
		if problem := scriptProblem(message); problem != "" {
			add("message %d: %s", i+1, problem)
		}
	}
	says := 0
	pictures := map[string]int{}
	for i, step := range s.Steps {
		given := []string{}
		if step.Call != nil {
			given = append(given, "call")
		}
		if step.Say != "" && !step.filled() {
			given = append(given, "say")
		}
		if step.Prompt != nil {
			given = append(given, "prompt")
		}
		if step.Attach != nil {
			given = append(given, "attach")
		}
		if step.Press != nil {
			given = append(given, "press")
		}
		if step.AwaitViewCall != nil {
			given = append(given, "await_view_call")
		}
		if len(given) != 1 {
			if len(given) == 0 {
				add("step %d: empty. A step is one of call, say, prompt, attach, press and await_view_call.", i+1)
			} else {
				add("step %d: gives %s. A step is one of call, say, prompt, attach, press and await_view_call.", i+1, strings.Join(given, " and "))
			}
			continue
		}
		switch {
		case step.Call != nil:
			says++
			if problem := step.Call.problem(); problem != "" {
				add("step %d, call: %s", i+1, problem)
			}
		case step.Say != "":
			says++
			if problem := scriptProblem(step.Say); problem != "" {
				add("step %d, say: %s", i+1, problem)
			}
		case step.Prompt != nil:
			says++
			if problem := step.Prompt.problem(); problem != "" {
				add("step %d, prompt: %s", i+1, problem)
			}
		case step.Attach != nil:
			says++
			if problem := step.Attach.problem(); problem != "" {
				add("step %d, attach: %s", i+1, problem)
			}
		case step.Press != nil:
			if step.Press.Button == "" {
				add("step %d, press: button missing. Give the button's name, as a screen reader reads it.", i+1)
			}
			if link := step.Press.Link; link != "" && link != LinkOpen && link != LinkCancel {
				add("step %d, press: link: %q is neither open nor cancel. Give what the driver chooses when the client asks before it opens the link.", i+1, link)
			}
			if problem := pictureProblem(step.Press.Picture, pictures, i); problem != "" {
				add("step %d, press: picture: %s", i+1, problem)
			}
		case step.AwaitViewCall != nil && step.AwaitViewCall.Tool == "":
			add("step %d, await_view_call: tool missing. Give the tool that the view calls.", i+1)
		}
	}
	if len(s.Steps) > 0 && says == 0 {
		add("no call, say, prompt or attach step, so the model is never asked anything.")
	}
	if problem := wordsProblem(s.ConversationTitle); problem != "" {
		add("conversation_title: %s", problem)
	}
	if s.AwaitViewCall != nil && s.AwaitViewCall.Tool == "" {
		add("await_view_call: tool missing. Give the tool that the view calls.")
	}
	for i, expectation := range s.Expect {
		if expectation.Label == "" {
			add("expect %d: label missing. Give what the matrix calls the check.", i+1)
		}
		if expectation.Path == "" {
			add("expect %d: path missing. Give where the value is in the result's structuredContent, such as note.id.", i+1)
		}
	}
	if s.ExpectError != nil {
		for _, problem := range s.ExpectError.problems() {
			add("%s.", problem)
		}
		if s.ClientTool {
			add("expect_error with client_tool: the server gets no call, so it answers with no error.")
		}
	}
	for i, text := range s.ExpectViewText {
		if strings.TrimSpace(text) == "" {
			add("expect_view_text %d: empty. An empty text is found in any view, so it checks nothing.", i+1)
		}
	}
	for i, need := range s.Needs {
		if need == "" {
			add("needs %d: empty.", i+1)
		}
	}
	return out
}

// keptPictureProblem is what is wrong with a scenario's view_picture or
// window_picture, or "": pressed are the names of the presses' pictures, and
// kept the scenarios' own picture names so far, by where they are given,
// which it adds this one to.
func keptPictureProblem(name string, pressed map[string]bool, kept map[string]string, where string) string {
	switch {
	case name == "":
		return ""
	case !pictureName.MatchString(name):
		return fmt.Sprintf("%q holds characters other than lower case letters, digits and _. The name is the kept picture's file name, such as images/vscode-chat/%s.png.", name, "showcase")
	case name == "view" || name == KeptCard:
		return fmt.Sprintf("%q is the name of a picture the folder keeps already. Give the picture another name.", name)
	case pressed[name]:
		return fmt.Sprintf("%q is also a press's picture. A kept picture needs a name of its own, because the name is its file's name.", name)
	}
	if first, ok := kept[name]; ok {
		return fmt.Sprintf("%q is also %s. A kept picture needs a name of its own, because the name is its file's name.", name, first)
	}
	kept[name] = where
	return ""
}

// pictureProblem is what is wrong with a press's picture name, or "": name is
// the picture's, step the press's index, and seen the steps of the
// scenario's pictures so far, which it adds this one to.
func pictureProblem(name string, seen map[string]int, step int) string {
	switch {
	case name == "":
		return ""
	case !pictureName.MatchString(name):
		return fmt.Sprintf("%q holds characters other than lower case letters, digits and _. The name ends the picture's file name, such as show_note-chat.picture-fullscreen.png.", name)
	case name == "view":
		return "\"view\" is the name of the view's own image. Give the picture another name, such as fullscreen."
	case name == KeptCard:
		return "\"card\" is the name under which a folder that keeps pictures keeps its card, the image of the view whose report the host rows come from. Give the picture another name, such as fullscreen."
	}
	if first, ok := seen[name]; ok {
		return fmt.Sprintf("%q is also step %d's picture. Each picture of a scenario needs a name of its own, because the name ends its file's name.", name, first+1)
	}
	seen[name] = step
	return ""
}

// scriptedTools are the tools that the scenario's scripts name, each
// alternative of a|b on its own.
func (s Scenario) scriptedTools() []string {
	var texts []string
	texts = append(texts, s.Messages...)
	for _, step := range s.Steps {
		switch {
		case step.Call != nil:
			texts = append(texts, "SCRIPT_"+step.Call.Tool)
		case step.Say != "":
			texts = append(texts, step.Say)
		}
	}
	var tools []string
	for _, text := range texts {
		if tool, _, ok := scripted.Parse(text); ok {
			tools = append(tools, strings.Split(tool, "|")...)
		}
	}
	return tools
}

// problem is what is wrong in a call step, or "".
func (c Call) problem() string {
	if c.Tool == "" {
		return "tool missing. Give the tool that the model calls, such as show_note."
	}
	if !toolName.MatchString(c.Tool) {
		return fmt.Sprintf("tool %q holds characters a tool's name does not have. Give the name without a client's prefix, or alternatives as a|b.", c.Tool)
	}
	if problem := wordsProblem(c.Say); problem != "" {
		return "say: " + problem
	}
	if problem := wordsProblem(c.Answer); problem != "" {
		return "answer: " + problem
	}
	if c.Question != nil {
		if problem := c.Question.problem(); problem != "" {
			return "question: " + problem
		}
	}
	if len(c.Arguments) == 0 {
		return ""
	}
	var arguments any
	if err := json.Unmarshal(c.Arguments, &arguments); err != nil {
		return "arguments are not JSON: " + err.Error()
	}
	if _, ok := arguments.(map[string]any); !ok {
		return "arguments are not a JSON object. Give them as an object, such as {\"id\": 1}."
	}
	return ""
}

// wordsProblem is what is wrong in words that a scenario gives a person or
// the model to say, or "".
func wordsProblem(words string) string {
	switch {
	case words == "":
		return ""
	case strings.TrimSpace(words) != words:
		return fmt.Sprintf("%q starts or ends with white space.", words)
	case strings.ContainsFunc(words, unicode.IsControl):
		return fmt.Sprintf("%q holds a line break or another control character, which some clients take as the end of the message. Write it on one line.", words)
	case strings.HasPrefix(words, "SCRIPT"):
		return fmt.Sprintf("%q starts with SCRIPT, which the scripted model reads as a script. Give the words that a person would use.", words)
	case strings.HasPrefix(words, "<"):
		return fmt.Sprintf("%q starts with <, which the scripted model reads as context that a client adds. Start with a word.", words)
	}
	return ""
}

// wordsProblems are the messages that the scripted model could not tell
// apart: the same words for another call, answer or title, and a
// conversation's title that is also a message, because VS Code's driver opens
// the conversation with the title. White space is not compared, as the model
// does not compare it.
func (c Config) wordsProblems() []string {
	squeeze := func(words string) string { return strings.Join(strings.Fields(words), "") }
	type said struct {
		script, answer, title, where string
	}
	var out []string
	seen := map[string]said{}
	for i, s := range c.Scenarios {
		for j, step := range s.Steps {
			words, now := step.Say, said{script: step.Say, title: s.ConversationTitle, where: fmt.Sprintf("scenario %d (%s), step %d", i+1, s.Name, j+1)}
			if step.Call != nil {
				script, err := step.Call.script()
				if err != nil {
					continue // the call's own problem
				}
				words, now.script, now.answer = script, script, step.Call.Answer
				if step.Call.Say != "" {
					words = step.Call.Say
				}
			}
			if step.Prompt != nil {
				words, now.script, now.answer = step.Prompt.Text, "the prompt "+step.Prompt.Name, step.Prompt.Answer
			}
			if step.Attach != nil {
				words, now.script, now.answer = step.Attach.Say, "a message with a resource", step.Attach.Answer
			}
			if words == "" {
				continue
			}
			first, ok := seen[squeeze(words)]
			if !ok {
				seen[squeeze(words)] = now
				continue
			}
			if first.script != now.script || first.answer != now.answer || first.title != now.title {
				out = append(out, fmt.Sprintf("%s: says %q, as %s does, with another call, answer or conversation_title. The scripted model tells messages apart by their words, so give one of them other words.", now.where, words, first.where))
			}
		}
	}
	for i, s := range c.Scenarios {
		if first, ok := seen[squeeze(s.ConversationTitle)]; ok && s.ConversationTitle != "" {
			out = append(out, fmt.Sprintf("scenario %d (%s): conversation_title: %q is also the message of %s. Give the title other words.", i+1, s.Name, s.ConversationTitle, first.where))
		}
	}
	return out
}

// scriptProblem is what is wrong in a message that should be a script, or "".
// A ${NAME} that the run fills in counts as a value.
func scriptProblem(message string) string {
	tool, _, ok := scripted.Parse(message)
	if !ok {
		return fmt.Sprintf("%q does not start with a script, such as SCRIPT show_note {\"id\": 1}. The scripted model answers it with text and calls no tool, so the step waits until it times out. A call step writes the script for you.", message)
	}
	trimmed := strings.TrimSpace(message)
	rest := strings.TrimSpace(trimmed[len("SCRIPT_")+len(tool):])
	if rest == "" {
		return ""
	}
	if !strings.HasPrefix(rest, "{") {
		return fmt.Sprintf("%q follows the tool's name, and it is not a JSON object, so the model would call %s with {}.", rest, tool)
	}
	decoder := json.NewDecoder(strings.NewReader(variable.ReplaceAllString(rest, "0")))
	var arguments map[string]any
	if err := decoder.Decode(&arguments); err != nil {
		return fmt.Sprintf("the arguments of %s are not a JSON object (%v), so the model would call it with {}.", tool, err)
	}
	if decoder.More() {
		return fmt.Sprintf("text follows the arguments of %s. End the message with the arguments.", tool)
	}
	return ""
}

// unknownFields names each field of raw, a decoded JSON object, that kind
// does not have, with where it is: encoding/json leaves such a field out
// without a word, so a misspelt field would check nothing.
func unknownFields(raw any, kind reflect.Type, where string) []string {
	kind = deref(kind)
	object, ok := raw.(map[string]any)
	if kind.Kind() != reflect.Struct || !ok {
		return nil
	}
	fields := map[string]reflect.Type{}
	for i := range kind.NumField() {
		name, _, _ := strings.Cut(kind.Field(i).Tag.Get("json"), ",")
		if name != "" && name != "-" {
			fields[name] = kind.Field(i).Type
		}
	}
	names := make([]string, 0, len(object))
	for name := range object {
		names = append(names, name)
	}
	slices.Sort(names)
	var out []string
	for _, name := range names {
		field, ok := fields[name]
		if !ok {
			out = append(out, fmt.Sprintf("%sunknown field %q, which the harness would ignore.%s", prefix(where), name, nearest(name, fields)))
			continue
		}
		field = deref(field)
		switch {
		case field.Kind() == reflect.Struct:
			out = append(out, unknownFields(object[name], field, join(where, name))...)
		case field.Kind() == reflect.Slice && deref(field.Elem()).Kind() == reflect.Struct:
			items, _ := object[name].([]any)
			for i, item := range items {
				label := fmt.Sprintf("%s %d", strings.TrimSuffix(name, "s"), i+1)
				if named, ok := item.(map[string]any); ok {
					if itemName, ok := named["name"].(string); ok && itemName != "" {
						label += " (" + itemName + ")"
					}
				}
				out = append(out, unknownFields(item, field.Elem(), join(where, label))...)
			}
		}
	}
	return out
}

func deref(kind reflect.Type) reflect.Type {
	for kind.Kind() == reflect.Pointer {
		kind = kind.Elem()
	}
	return kind
}

func join(where, part string) string {
	if where == "" {
		return part
	}
	return where + ", " + part
}

func prefix(where string) string {
	if where == "" {
		return ""
	}
	return where + ": "
}

// nearest suggests the known field closest to a misspelt one, when one is
// close: at most two letters added, left out or changed.
func nearest(name string, fields map[string]reflect.Type) string {
	best, distance := "", 3
	for field := range fields {
		if d := editDistance(name, field); d < distance || (d == distance && field < best) {
			best, distance = field, d
		}
	}
	if best == "" {
		return ""
	}
	return fmt.Sprintf(" Did you mean %q?", best)
}

// editDistance is the number of letters to add, leave out or change to turn
// a into b.
func editDistance(a, b string) int {
	previous := make([]int, len(b)+1)
	for j := range previous {
		previous[j] = j
	}
	for i := 1; i <= len(a); i++ {
		current := make([]int, len(b)+1)
		current[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			current[j] = min(previous[j]+1, current[j-1]+1, previous[j-1]+cost)
		}
		previous = current
	}
	return previous[len(b)]
}
