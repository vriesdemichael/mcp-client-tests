package record

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The docs for agents describe every field of the config and every check a
// record makes (ADR-011). These tests read the code for what exists and fail
// when the docs leave something out, or describe a check that no longer
// exists.

func readDoc(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile("../docs/agents/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// configFields are the JSON names of every field a consumer writes in
// clienttests.json.
func configFields() []string {
	var names []string
	for _, value := range []any{Config{}, Scenario{}, Step{}, Call{}, Question{}, Prompt{}, Attach{}, Press{}, ViewCall{}, Expectation{}, ExpectedError{}} {
		kind := reflect.TypeOf(value)
		for i := range kind.NumField() {
			name, _, _ := strings.Cut(kind.Field(i).Tag.Get("json"), ",")
			if name != "" && name != "-" && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	return names
}

func TestScenarioDocsDescribeEveryField(t *testing.T) {
	doc := readDoc(t, "scenarios.md")
	fields := configFields()
	if len(fields) < 15 {
		t.Fatalf("found only %d fields in the config's types: %v", len(fields), fields)
	}
	for _, field := range fields {
		if !strings.Contains(doc, "`"+field+"`") {
			t.Errorf("docs/agents/scenarios.md does not describe the field %q", field)
		}
	}
}

// documentedID is how records.md writes a check's id: a scenario's checks
// with the placeholder <scenario> in front, the others as they are.
func documentedID(id string, inScenario bool) string {
	if inScenario {
		return "<scenario>." + id
	}
	return id
}

// madeChecks reads record.go for the ids of the checks it makes: each
// add("name", ...) and id("name") of a scenario's checks, an add whose id is
// "expect." and a path, and each Check{ID: "..."} literal. The host rows are
// the ids of hostLabels.
func madeChecks(t *testing.T) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "record.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	keep := func(id string) {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	literal := func(expr ast.Expr) (string, bool) {
		lit, ok := expr.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return "", false
		}
		value, err := strconv.Unquote(lit.Value)
		return value, err == nil
	}
	ast.Inspect(file, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.CallExpr:
			fun, ok := node.Fun.(*ast.Ident)
			if !ok || (fun.Name != "add" && fun.Name != "id") || len(node.Args) == 0 {
				return true
			}
			if name, ok := literal(node.Args[0]); ok {
				keep(documentedID(name, true))
			} else if sum, ok := node.Args[0].(*ast.BinaryExpr); ok {
				prefix, _ := literal(sum.X)
				if rest, ok := map[string]string{"expect.": "<path>", "link.": "<n>", "question.": "<n>", "prompt.": "<n>", "attach.": "<n>", "template.": "<n>", "completion.": "<n>"}[prefix]; ok {
					keep(documentedID(prefix+rest, true))
				}
			}
		case *ast.CompositeLit:
			// A Check{...}, or a []Check{{...}} whose elements leave out
			// their type.
			checks := []*ast.CompositeLit{}
			switch kind := node.Type.(type) {
			case *ast.Ident:
				if kind.Name == "Check" {
					checks = append(checks, node)
				}
			case *ast.ArrayType:
				if element, ok := kind.Elt.(*ast.Ident); ok && element.Name == "Check" {
					for _, element := range node.Elts {
						if check, ok := element.(*ast.CompositeLit); ok && check.Type == nil {
							checks = append(checks, check)
						}
					}
				}
			}
			for _, check := range checks {
				for _, element := range check.Elts {
					pair, ok := element.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					if key, ok := pair.Key.(*ast.Ident); ok && key.Name == "ID" {
						if id, ok := literal(pair.Value); ok {
							keep(documentedID(id, false))
						}
					}
				}
			}
		}
		return true
	})
	for id := range hostLabels {
		keep("host." + id)
	}
	return ids
}

func TestRecordDocsDescribeEveryCheck(t *testing.T) {
	doc := readDoc(t, "records.md")
	ids := madeChecks(t)
	// A floor, so a change in how record.go is written cannot make this
	// test read nothing and pass.
	for _, want := range []string{"connection.initialize", "connection.declares_views", "<scenario>.view_drew", "<scenario>.expect.<path>", "<scenario>.client_tool.answers", "<scenario>.ran", "host.press.message"} {
		if !slices.Contains(ids, want) {
			t.Fatalf("did not find the check %s in record.go: %v", want, ids)
		}
	}
	for _, id := range ids {
		if !strings.Contains(doc, "`"+id+"`") {
			t.Errorf("docs/agents/records.md does not describe the check %s", id)
		}
	}
}

func TestRecordDocsDescribeOnlyChecksThatExist(t *testing.T) {
	doc := readDoc(t, "records.md")
	ids := madeChecks(t)
	documented := regexp.MustCompile("`((?:<scenario>|connection|host)\\.[A-Za-z_.<>]+)`").FindAllStringSubmatch(doc, -1)
	if len(documented) < 40 {
		t.Fatalf("found only %d check ids in docs/agents/records.md", len(documented))
	}
	for _, match := range documented {
		if !slices.Contains(ids, match[1]) {
			t.Errorf("docs/agents/records.md describes %s, which no record makes", match[1])
		}
	}
}
