package scripted

import (
	"encoding/json"
	"strings"
	"unicode"
)

// Line is one message of a scenario that the person types, and what the
// model does with it. A scenario may give the message in a person's words,
// which carry no script: the model then finds the script by the words.
type Line struct {
	// Words are the message as the driver types it.
	Words string
	// Script is the script the message stands for, which may be Words.
	Script string
	// Answer is the text that ends the message's turn, Done when empty.
	Answer string
	// Prompt is true for a message that a prompt of the server's gives. Words
	// are how it starts, and it stands for no script: the model answers it.
	Prompt bool
	// Attached is true for a message that has a resource of the server's before
	// its words. Words are how it ends, and it stands for no script.
	Attached bool
	// Title is the title that the scenario gives its conversation, or empty.
	Title string
}

// OK is the answer to a message that no scenario says, such as one that a
// view sends, or a message that a driver types to warm a client up.
const OK = "OK."

// line is the scenario's message that text is, and whether it is one. Text
// may have a client's context around the message, in tagged blocks. White
// space is not compared, because typing and clients change it.
func line(lines []Line, text string) (Line, bool) {
	said := squeezed(withoutContext(text))
	for _, l := range lines {
		words := squeezed(l.Words)
		if words == "" || l.Prompt || l.Attached {
			continue
		}
		if rest, ok := strings.CutPrefix(said, words); ok && (rest == "" || strings.HasPrefix(rest, "<")) {
			return l, true
		}
	}
	return Line{}, false
}

// answered is the message that text is of those that the model answers without
// a call, and whether it is one: a message that starts as a prompt of a
// scenario does, or that ends as one with a resource attached does. A client's
// request for a title has words of its own around the message it quotes, so it
// is none.
func answered(lines []Line, text string) (Line, bool) {
	said := squeezed(withoutContext(text))
	for _, l := range lines {
		words := squeezed(l.Words)
		if words == "" {
			continue
		}
		if l.Prompt && strings.HasPrefix(said, words) || l.Attached && strings.HasSuffix(said, words) {
			return l, true
		}
	}
	return Line{}, false
}

// quoted is the scenario's message that text quotes, as a client's request
// for a title does: the longest, when one message holds another.
func quoted(lines []Line, text string) (Line, bool) {
	said := squeezed(text)
	var found Line
	longest := 0
	for _, l := range lines {
		if words := squeezed(l.Words); len(words) > longest && strings.Contains(said, words) {
			found, longest = l, len(words)
		}
	}
	return found, longest > 0
}

// squeezed is text without its white space.
func squeezed(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, text)
}

// scriptOf is the script that text is, itself or by its words, or "".
func scriptOf(lines []Line, text string) string {
	if l, ok := line(lines, text); ok {
		return l.Script
	}
	if _, _, ok := Parse(text); ok {
		return text
	}
	return ""
}

// aside answers a request that no script is in: a client's request for a
// title or a suggestion, or a message that no scenario says. It calls no
// tool. A title is the one that the scenario gives, or else the message
// itself, in the form the client asks for. structured is true when the
// request asks for JSON.
func aside(lines []Line, said string, structured bool) string {
	if strings.Contains(said, "SUGGESTION MODE") {
		// The person's next message is the scenario's to give.
		return ""
	}
	if !strings.Contains(strings.ToLower(said), "title") {
		return OK
	}
	l, ok := quoted(lines, said)
	title := l.Title
	if title == "" && !l.Prompt {
		title = l.Words
	}
	if !ok || title == "" || (l.Title == "" && l.Words == l.Script) {
		return Untitled
	}
	switch {
	case structured:
		encoded, _ := json.Marshal(map[string]string{"title": title, "description": title})
		return string(encoded)
	case strings.Contains(said, "<title>"):
		return "<title>" + title + "</title>"
	}
	return title
}
