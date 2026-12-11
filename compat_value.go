package main

// How the compatibility pages show a check's value. An expected file holds
// a value as the record or the probe's view reported it, and what a host
// declares or allows is reported as JSON, such as {"text":{}} or
// ["inline","fullscreen"]. The pages write such a value out as its names and
// items, in the file's own words and order, and a proof page shows the check
// below it as the file holds it. Nothing is cut and nothing is added but the
// words for an empty object and an empty list.

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
)

// Words for what JSON says with no word at all.
const (
	// plainEmptyObject is an object with no member: what a host declares
	// without saying more about it.
	plainEmptyObject = "no options"
	// plainEmptyList is a list with no item.
	plainEmptyList = "none"
)

// A jsonMember is a member of a JSON object, in the order its text has it.
type jsonMember struct {
	name  string
	value any
}

// readJSON reads one JSON value from the decoder: an object as its members
// in order, a list as its items, and a number as its text.
func readJSON(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return token, nil
	}
	if delim == '[' {
		items := []any{}
		for decoder.More() {
			item, err := readJSON(decoder)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		_, err := decoder.Token()
		return items, err
	}
	members := []jsonMember{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		// The decoder gives an object's name as a string, or an error.
		name, _ := token.(string)
		value, err := readJSON(decoder)
		if err != nil {
			return nil, err
		}
		members = append(members, jsonMember{name: name, value: value})
	}
	_, err = decoder.Token()
	return members, err
}

// plainScalar is a string, a number, true, false or null as a word, and
// false for anything else and for a string that would not read as one word
// among others: an empty one, or one that holds what parts items.
func plainScalar(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		return v, v != "" && !strings.Contains(v, ", ") && !strings.Contains(v, "; ") && strings.TrimSpace(v) == v
	case json.Number:
		return v.String(), true
	case bool:
		if v {
			return "true", true
		}
		return "false", true
	case nil:
		return "null", true
	}
	return "", false
}

// plainList is a list of scalars with commas between them.
func plainList(items []any) (string, bool) {
	if len(items) == 0 {
		return plainEmptyList, true
	}
	words := make([]string, 0, len(items))
	for _, item := range items {
		word, ok := plainScalar(item)
		if !ok {
			return "", false
		}
		words = append(words, word)
	}
	return strings.Join(words, ", "), true
}

// plainObject is an object's members. A member that is an empty object is
// its name alone, so {"image":{},"text":{}} is "image, text". Any other
// member is its name, a colon and its value, and such members are parted by
// semicolons, because a member that is a list has commas of its own.
func plainObject(members []jsonMember) (string, bool) {
	if len(members) == 0 {
		return plainEmptyObject, true
	}
	parts := make([]string, 0, len(members))
	separator := ", "
	for _, member := range members {
		if name, ok := plainScalar(member.name); !ok || strings.Contains(name, ": ") {
			return "", false
		}
		var text string
		ok := false
		switch value := member.value.(type) {
		case []jsonMember:
			if len(value) == 0 {
				parts = append(parts, member.name)
				continue
			}
		case []any:
			text, ok = plainList(value)
		default:
			text, ok = plainScalar(value)
		}
		if !ok {
			return "", false
		}
		parts = append(parts, member.name+": "+text)
		separator = "; "
	}
	return strings.Join(parts, separator), true
}

// plainValue is a check's value as the pages show it. A value that is a JSON
// object or list is written out as its names and items; any other value, and
// JSON that goes deeper than names and items, is shown as it is.
func plainValue(value string) string {
	if !strings.HasPrefix(value, "{") && !strings.HasPrefix(value, "[") {
		return value
	}
	decoder := json.NewDecoder(bytes.NewReader([]byte(value)))
	decoder.UseNumber()
	read, err := readJSON(decoder)
	if err != nil {
		return value
	}
	if _, err := decoder.Token(); err != io.EOF {
		return value
	}
	var text string
	ok := false
	switch v := read.(type) {
	case []jsonMember:
		text, ok = plainObject(v)
	case []any:
		text, ok = plainList(v)
	}
	if !ok {
		return value
	}
	return text
}

// plainly reports whether a row's values are shown written out. They are
// not when two values of the row that differ would then read the same, at
// any version the pages show: the row then shows each value as its file
// holds it.
func (s compatSite) plainly(row compatRow) bool {
	shown := map[string]string{}
	for _, versions := range [][]compatVersion{s.columns, s.history} {
		for _, v := range versions {
			check, ok := v.checks[row.ID]
			if !ok {
				continue
			}
			text := plainValue(check.Value)
			if other, seen := shown[text]; seen && other != check.Value {
				return false
			}
			shown[text] = check.Value
		}
	}
	return true
}
