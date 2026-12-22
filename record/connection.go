package record

import (
	"slices"
	"strings"
	"time"
)

// declaresElicitation says whether capabilities declare that the client can
// ask the person a question of the server's, in mode: form or url. An
// elicitation capability without a mode is form alone, as it was before the
// protocol had modes.
func declaresElicitation(capabilities map[string]any, mode string) bool {
	declared, ok := capabilities["elicitation"].(map[string]any)
	if !ok {
		return false
	}
	if len(declared) == 0 {
		return mode == "form"
	}
	_, ok = declared[mode]
	return ok
}

// declaresQuestions says whether the client declared, in any of its requests,
// that it can ask the person a question in mode.
func declaresQuestions(all []exchange, mode string) bool {
	return slices.ContainsFunc(all, func(e exchange) bool {
		capabilities, _ := e.request.Params["capabilities"].(map[string]any)
		if e.request.Method != "initialize" {
			meta, _ := e.request.Params["_meta"].(map[string]any)
			capabilities, _ = meta["io.modelcontextprotocol/clientCapabilities"].(map[string]any)
		}
		return declaresElicitation(capabilities, mode)
	})
}

// served is what the server said it serves, by the capability's name, in its
// answers to initialize and server/discover.
func served(inSurface []exchange) map[string]bool {
	capabilities := map[string]bool{}
	for _, e := range inSurface {
		if (e.request.Method != "initialize" && e.request.Method != "server/discover") || e.response == nil {
			continue
		}
		stated, _ := e.response.Result["capabilities"].(map[string]any)
		for name := range stated {
			capabilities[name] = true
		}
	}
	return capabilities
}

// asked says whether the client asked the server for one of its lists of its
// own accord. A view can ask its host for the server's resources too, and
// the host then asks the server in the same words. So a request made after
// the client first read a view's page may be a view's, and tells nothing.
func asked(inSurface []exchange, method, capability string) (Status, string) {
	var firstPage time.Time
	for _, e := range inSurface {
		uri, _ := e.request.Params["uri"].(string)
		if e.request.Method == "resources/read" && strings.HasPrefix(uri, "ui://") && (firstPage.IsZero() || e.at.Before(firstPage)) {
			firstPage = e.at
		}
	}
	later := false
	for _, e := range inSurface {
		if e.request.Method != method {
			continue
		}
		if firstPage.IsZero() || e.at.Before(firstPage) {
			return Works, ""
		}
		later = true
	}
	switch {
	case later:
		return Untested, "asked only after the client had read a view's page, so a view may have asked"
	case !served(inSurface)[capability]:
		return Untested, "the server does not say that it serves " + capability
	}
	return NotHere, ""
}
