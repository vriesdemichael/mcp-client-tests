package record

import (
	"slices"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/tap"
)

// ErrorHasNoView is why a call has no view: its client told the server of no
// views, and the server answered the call with an error. Claude Desktop, which
// draws views without saying so, draws none of an error.
const ErrorHasNoView = "the server answered with an error, and a client that declares no views draws none of one"

// NoView is why a scenario that started at a time has had no view, or "" when
// it may have one. A driver asks before it waits for a view or presses in one.
func NoView(entries []tap.Entry, started time.Time) string {
	all := exchanges(entries)
	if onlyErrors(all, slices.DeleteFunc(slices.Clone(all), func(e exchange) bool { return e.at.Before(started) })) {
		return ErrorHasNoView
	}
	return ""
}

// onlyErrors reports whether a scenario can have had no view because the
// server answered each of its calls that have one with an error, in a client
// that declares no views. all are the run's exchanges, which hold the tools'
// listing, and scenario those of the scenario. A view's own calls do not
// matter: a view that calls comes of a call that was answered without one.
func onlyErrors(all, scenario []exchange) bool {
	errors := 0
	for _, e := range scenario {
		name := callName(e)
		if name == "" || viewURI(all, name) == "" {
			continue
		}
		if !answeredWithError(e) {
			return false
		}
		errors++
	}
	return errors > 0 && !declaresViews(all)
}

func answeredWithError(e exchange) bool {
	return e.response != nil && e.response.Result["isError"] == true
}

// declaresViews reports whether the client told the server, on any connection,
// that it draws MCP Apps views: in initialize, or in a request's _meta.
func declaresViews(all []exchange) bool {
	return slices.ContainsFunc(all, func(e exchange) bool {
		capabilities, _ := e.request.Params["capabilities"].(map[string]any)
		if e.request.Method != "initialize" {
			meta, _ := e.request.Params["_meta"].(map[string]any)
			capabilities, _ = meta["io.modelcontextprotocol/clientCapabilities"].(map[string]any)
		}
		_, declared := viewsDeclared(capabilities)
		return declared
	})
}

// viewsDeclared is what a client's capabilities say of MCP Apps views, and
// whether they say anything.
func viewsDeclared(capabilities map[string]any) (any, bool) {
	extensions, _ := capabilities["extensions"].(map[string]any)
	declared, ok := extensions["io.modelcontextprotocol/ui"]
	return declared, ok
}
