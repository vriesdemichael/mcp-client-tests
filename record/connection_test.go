package record

import (
	"testing"
	"time"
)

func TestAnElicitationWithoutAModeIsAForm(t *testing.T) {
	for _, test := range []struct {
		name         string
		capabilities map[string]any
		form, url    bool
	}{
		{"none", map[string]any{}, false, false},
		{"no mode", map[string]any{"elicitation": map[string]any{}}, true, false},
		{"url alone", map[string]any{"elicitation": map[string]any{"url": map[string]any{}}}, false, true},
		{"both", map[string]any{"elicitation": map[string]any{"form": map[string]any{}, "url": map[string]any{}}}, true, true},
	} {
		if form, url := declaresElicitation(test.capabilities, "form"), declaresElicitation(test.capabilities, "url"); form != test.form || url != test.url {
			t.Errorf("%s: form %t, url %t", test.name, form, url)
		}
	}
}

func TestAListAViewMayHaveAskedForTellsNothing(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	request := func(second int, method string, params map[string]any) exchange {
		return exchange{at: start.Add(time.Duration(second) * time.Second), request: message{Method: method, Params: params}}
	}
	discover := request(0, "server/discover", nil)
	discover.response = &message{Result: map[string]any{"capabilities": map[string]any{"resources": map[string]any{}}}}
	page := request(2, "resources/read", map[string]any{"uri": "ui://probe/page.html"})
	for _, test := range []struct {
		name      string
		exchanges []exchange
		want      Status
	}{
		{"asked as it connected", []exchange{discover, request(1, "resources/list", nil), page}, Works},
		{"asked, and draws no views", []exchange{discover, request(1, "resources/list", nil)}, Works},
		{"asked once a view was drawn", []exchange{discover, page, request(3, "resources/list", nil)}, Untested},
		{"never asked", []exchange{discover, page}, NotHere},
		{"the server serves none", []exchange{page}, Untested},
	} {
		if got, note := asked(test.exchanges, "resources/list", "resources"); got != test.want {
			t.Errorf("%s: got %s (%s), want %s", test.name, got, note, test.want)
		}
	}
}
