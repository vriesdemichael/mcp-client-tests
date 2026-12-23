package record

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/tap"
)

// ExpectedError says when the scenario's last call is right to answer with an
// error. Each field is the text that the error starts with, or true for any.
type ExpectedError struct {
	// WithoutViews is the error for a client that told the server of no
	// views: a server knows no more of a client than what it declares.
	WithoutViews any `json:"without_views,omitempty"`
	// Declined is the error once the call's question was declined or
	// closed, by the person or by the client on its own.
	Declined any `json:"declined,omitempty"`
}

// problems are what is wrong with the field as a config gives it.
func (e ExpectedError) problems() []string {
	var out []string
	if e.WithoutViews == nil && e.Declined == nil {
		out = append(out, "expect_error gives neither without_views nor declined, so no error would be expected")
	}
	for _, given := range []struct {
		name  string
		value any
	}{{"without_views", e.WithoutViews}, {"declined", e.Declined}} {
		text, isText := given.value.(string)
		if given.value != nil && given.value != true && (!isText || strings.TrimSpace(text) == "") {
			out = append(out, "expect_error's "+given.name+" is neither true nor the text that the error starts with")
		}
	}
	return out
}

// expectedError is one error that a call was right to answer with.
type expectedError struct {
	// starts is the text it starts with, or empty for any.
	starts string
	// why says when the scenario expects it.
	why string
}

// expectedErrors are the errors that the scenario expects of its last call in
// this run: none, one, or, where both cases hold, either.
func (s Scenario) expectedErrors(all []exchange, last exchange, entries []tap.Entry, end time.Time) []expectedError {
	if s.ExpectError == nil {
		return nil
	}
	var out []expectedError
	add := func(given any, why string) {
		starts, _ := given.(string)
		out = append(out, expectedError{starts: starts, why: why})
	}
	if s.ExpectError.WithoutViews != nil && !declaresViews(all) {
		add(s.ExpectError.WithoutViews, "in a client that declares no views")
	}
	if s.ExpectError.Declined != nil && questionDeclined(last, entries, end) {
		add(s.ExpectError.Declined, "once its question is declined or closed")
	}
	return out
}

// questionDeclined reports whether a question of the call was answered with
// decline or cancel: a question that the server asked during it, or, from
// protocol 2026-07-28 on, one whose answer the call itself carries.
func questionDeclined(call exchange, entries []tap.Entry, end time.Time) bool {
	refusal := func(answer any) bool { return answer == "decline" || answer == "cancel" }
	answers, _ := call.request.Params["inputResponses"].(map[string]any)
	for _, answer := range answers {
		if given, ok := answer.(map[string]any); ok && refusal(given["action"]) {
			return true
		}
	}
	return slices.ContainsFunc(AskedSince(entries, call.at), func(q Asked) bool {
		return !q.Time.After(end) && refusal(q.Answer)
	})
}

// judgeError compares the server's answer with the errors expected. came is
// whether it is one of them, and wrong what is wrong with it, or "".
func judgeError(expected []expectedError, response *message) (came bool, wrong string) {
	failed := response.Result["isError"] == true
	if !failed {
		if len(expected) == 0 {
			return false, ""
		}
		return false, "the server answered without the error that the scenario expects " + expected[0].why
	}
	said := errorText(response)
	if len(expected) == 0 {
		return false, "the server answered with an error: " + said
	}
	var wanted []string
	for _, e := range expected {
		if strings.HasPrefix(strings.TrimSpace(firstText(response)), strings.TrimSpace(e.starts)) {
			return true, ""
		}
		wanted = append(wanted, fmt.Sprintf("%q", e.starts))
	}
	return false, fmt.Sprintf("the server answered with another error than the one expected, which starts with %s: %s", strings.Join(wanted, " or "), said)
}
