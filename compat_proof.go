package main

// Which of the pictures that the probe's folder keeps (record.RunPictures)
// proves each row of the compatibility table: the picture a proof page shows
// first, above the check's source. A row that no picture shows more plainly
// than the probe's card proves has none, and its page shows the card, as the
// card is the view's own account of what it measured. A test fails for a row
// of the table that is not here, and for a name that the probe does not keep.

import (
	"fmt"
	"strings"

	"github.com/vriesdemichael/mcp-client-tests/record"
)

// proofPictures are the picture that proves each row of the table, by the
// row's id; "" for none.
var proofPictures = map[string]string{
	"connection.initialize":     "",
	"connection.protocol":       "",
	"connection.declares_views": "",

	"connection.declares_elicitation_form":   "",
	"connection.declares_elicitation_url":    "",
	"connection.lists_resources":             "",
	"connection.lists_resource_templates":    "",
	"connection.lists_prompts":               "",
	"connection.runs_prompts":                "",
	"connection.attaches_resources":          "",
	"connection.attaches_template_resources": "",
	"connection.completes_arguments":         "",

	"probe.offered":     "",
	"probe.called":      "",
	"probe.result_form": "",
	"probe.view_read":   "",
	"probe.view_drew":   "",
	"probe.view_fits":   "",
	"probe.view_calls":  "",
	"probe.page_report": "",

	"host.info":                        "",
	"host.declares.serverTools":        "",
	"host.declares.serverResources":    "",
	"host.declares.openLinks":          "showcase", // its Open a link button
	"host.declares.message":            "message",
	"host.declares.updateModelContext": "",
	"host.declares.downloadFile":       "showcase", // its Download a file button
	"host.declares.logging":            "",
	"host.fullscreen":                  "fullscreen",
	"host.pip":                         "showcase", // its Picture-in-picture button
	"host.container":                   "inline",
	"host.result":                      "showcase", // "From the tool's result:"
	"host.page_age":                    "",
	"host.tool_input":                  "showcase", // "Showing:"
	"host.tools_call":                  "showcase", // "From the server:"
	"host.model_only_call":             "",
	"host.tools_list":                  "",
	"host.resources_list":              "",
	"host.resources_read":              "showcase", // the picture read through the client
	"host.meta_kib":                    "",
	"host.model_context":               "",
	"host.data_image":                  "showcase", // the data: picture
	"host.csp_blocks":                  "",
	"host.csp_image":                   "showcase", // the picture from an undeclared address
	"host.csp_listed":                  "",
	"host.csp_listed_img":              "showcase", // the picture from the declared address
	"host.policy":                      "",
	"host.size":                        "inline",
	"host.report":                      "",
	"host.press.fullscreen":            "fullscreen",
	"host.press.inline":                record.KeptCard, // the card, back inline
	"host.press.clipboard":             "",
	"host.press.message":               "message",
	"host.press.link_own_scheme":       "link_own_scheme",
	"host.press.link_other_scheme":     "link_other_scheme",
}

// A pictureKind says what a kept picture is, for its caption.
type pictureKind struct {
	// Kind is "card", "press", "view" or "window".
	Kind string
	// Scenario is the scenario of a view's or a window's picture.
	Scenario string
}

// pictureKinds are what each picture name of a consumer folder is: the card,
// and each scenario's view_picture and window_picture. A name with a press's
// note is a press's picture.
func pictureKinds(config record.Config) map[string]pictureKind {
	kinds := map[string]pictureKind{record.KeptCard: {Kind: "card"}}
	for _, scenario := range config.Scenarios {
		if scenario.ViewPicture != "" {
			kinds[scenario.ViewPicture] = pictureKind{Kind: "view", Scenario: scenario.Name}
		}
		if scenario.WindowPicture != "" {
			kinds[scenario.WindowPicture] = pictureKind{Kind: "window", Scenario: scenario.Name}
		}
	}
	return kinds
}

// ofWindow tells whether a picture shows the client's whole window: a press's
// picture or a scenario's window_picture. A phone shows such a picture at the
// width of the page, where the card and a view keep their own size.
func (s compatSite) ofWindow(name string, picture compatImage) bool {
	return picture.Press.Button != "" || s.kinds[name].Kind == "window"
}

// pictureCaption says what a picture of a client surface is, from what the
// folder knows of it: the card, a press's picture with what the driver said,
// or a scenario's view or window.
func (s compatSite) pictureCaption(name string, picture compatImage, v compatVersion) string {
	client := v.Name + " " + v.Surface + " " + v.Version
	if picture.Press.Button != "" {
		caption := fmt.Sprintf("%s's window after a press of %q in the probe's view.", client, picture.Press.Button)
		if note, ok := strings.CutPrefix(picture.Press.Said, "written; "); ok && note != "" {
			caption += " The driver noted: " + note + "."
		}
		return caption
	}
	switch kind := s.kinds[name]; kind.Kind {
	case "card":
		return fmt.Sprintf("The probe's card as %s drew it.", client)
	case "view":
		return fmt.Sprintf("The view of the scenario %s as %s drew it.", kind.Scenario, client)
	case "window":
		return fmt.Sprintf("%s's window when the scenario %s ended.", client, kind.Scenario)
	}
	return fmt.Sprintf("The picture %s of %s.", name, client)
}
