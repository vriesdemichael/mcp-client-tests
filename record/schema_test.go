package record

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
)

// The JSON Schema in docs/ is what an editor checks clienttests.json
// against, so it must describe the fields that the harness reads, no more
// and no fewer, and accept every config that the harness loads.

const schemaFile = "../docs/clienttests.schema.json"

func loadSchema(t *testing.T) (*jsonschema.Schema, *jsonschema.Resolved) {
	t.Helper()
	content, err := os.ReadFile(schemaFile)
	if err != nil {
		t.Fatal(err)
	}
	var schema jsonschema.Schema
	if err := json.Unmarshal(content, &schema); err != nil {
		t.Fatal(err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &schema, resolved
}

// jsonFields are the JSON names of a type's fields.
func jsonFields(value any) []string {
	var names []string
	kind := reflect.TypeOf(value)
	for i := range kind.NumField() {
		if name, _, _ := strings.Cut(kind.Field(i).Tag.Get("json"), ","); name != "" && name != "-" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func propertyNames(schema *jsonschema.Schema) []string {
	var names []string
	for name := range schema.Properties {
		names = append(names, name)
	}
	for _, option := range schema.OneOf {
		for name := range option.Properties {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func TestSchemaDescribesEveryField(t *testing.T) {
	t.Parallel()
	schema, _ := loadSchema(t)
	for definition, value := range map[string]any{
		"":            Config{},
		"scenario":    Scenario{},
		"step":        Step{},
		"call":        Call{},
		"press":       Press{},
		"view_call":   ViewCall{},
		"expectation": Expectation{},
	} {
		described := schema
		if definition != "" {
			described = schema.Defs[definition]
			if described == nil {
				t.Errorf("the schema has no definition %s", definition)
				continue
			}
		}
		if got, want := propertyNames(described), jsonFields(value); !slices.Equal(got, want) {
			t.Errorf("the schema's %q has the fields %v, the harness reads %v", definition, got, want)
		}
	}
}

// docConfigs are the configs that the docs and the repository show: every
// JSON block in a Markdown file that holds scenarios, and every
// clienttests.json, by where each is.
func docConfigs(t *testing.T) map[string][]byte {
	t.Helper()
	configs := map[string][]byte{}
	block := regexp.MustCompile("(?s)```json\n(.*?)```")
	err := filepath.WalkDir("..", func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && (entry.Name() == "node_modules" || entry.Name() == "site" || entry.Name() == "out" || strings.HasPrefix(entry.Name(), ".")) && path != ".." {
			return filepath.SkipDir
		}
		switch {
		case entry.Name() == "clienttests.json":
			content, err := os.ReadFile(path) //nolint:gosec // the repository's own file
			if err != nil {
				return err
			}
			configs[path] = content
		case strings.HasSuffix(path, ".md"):
			content, err := os.ReadFile(path) //nolint:gosec // the repository's own file
			if err != nil {
				return err
			}
			for i, match := range block.FindAllSubmatch(content, -1) {
				if strings.Contains(string(match[1]), `"scenarios"`) {
					configs[path+" block "+string(rune('1'+i))] = match[1]
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(configs) < 4 {
		t.Fatalf("found only %d configs: %v", len(configs), configs)
	}
	return configs
}

// Every config that the docs or the repository show loads in the harness,
// and the schema accepts it, so a reader who copies one starts from a file
// that works.
func TestEveryShownConfigLoads(t *testing.T) {
	t.Parallel()
	_, resolved := loadSchema(t)
	for where, content := range docConfigs(t) {
		if _, problems := ParseConfig(content); len(problems) > 0 {
			t.Errorf("%s does not load: %v", where, problems)
		}
		var instance any
		if err := json.Unmarshal(content, &instance); err != nil {
			t.Errorf("%s: %v", where, err)
			continue
		}
		if err := resolved.Validate(instance); err != nil {
			t.Errorf("%s does not match the schema: %v", where, err)
		}
	}
}

// The schema refuses what LoadConfig refuses, where a schema can say it.
func TestSchemaRefusesMistakes(t *testing.T) {
	t.Parallel()
	_, resolved := loadSchema(t)
	scenario := func(fields string) string {
		return `{"server": "notes", "scenarios": [{"name": "show_note", "title": "show a note", ` + fields + `}]}`
	}
	for name, config := range map[string]string{
		"a misspelt field":         scenario(`"steps": [{"call": {"tool": "show"}}], "expect_view_txt": ["x"]`),
		"a misspelt step":          scenario(`"steps": [{"cal": {"tool": "show"}}]`),
		"a step of two":            scenario(`"steps": [{"call": {"tool": "show"}, "press": {"button": "Edit"}}]`),
		"a say that is no script":  scenario(`"steps": [{"say": "show note 1"}]`),
		"arguments that are text":  scenario(`"steps": [{"call": {"tool": "show", "arguments": "{\"id\": 1}"}}]`),
		"steps and messages":       scenario(`"steps": [{"call": {"tool": "show"}}], "messages": ["SCRIPT_show"]`),
		"no steps":                 scenario(`"expect": []`),
		"a press without a button": scenario(`"steps": [{"call": {"tool": "show"}}, {"press": {"view_text": "x"}}]`),
		"a picture with capitals":  scenario(`"steps": [{"call": {"tool": "show"}}, {"press": {"button": "Edit", "picture": "Full"}}]`),
		"a picture named view":     scenario(`"steps": [{"call": {"tool": "show"}}, {"press": {"button": "Edit", "picture": "view"}}]`),
		"a server with capitals":   `{"server": "Notes", "scenarios": [{"name": "a", "title": "a", "messages": ["SCRIPT_a"]}]}`,
		"a name with a space":      `{"server": "notes", "scenarios": [{"name": "show note", "title": "a", "messages": ["SCRIPT_a"]}]}`,
	} {
		var instance any
		if err := json.Unmarshal([]byte(config), &instance); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if resolved.Validate(instance) == nil {
			t.Errorf("%s: the schema accepts it", name)
		}
		if _, problems := ParseConfig([]byte(config)); len(problems) == 0 {
			t.Errorf("%s: LoadConfig accepts it", name)
		}
	}
}
