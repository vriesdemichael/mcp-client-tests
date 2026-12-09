package main

// Which app, and which surface of it, a report of the client check came
// from. No one field says it: an app's web page and its desktop app may give
// the same name and version in the MCP connection and in ui/initialize. So
// the results read the app's name from what the host told the view, and the
// surface from what the view saw of its own surroundings, and say beside
// each which field it was read from (docs/assumptions.md, "The client
// check").

import (
	"regexp"
	"strings"
)

// identity is the app and surface a run is counted under.
type identity struct {
	// Name is the app's name: the host's, as it told the view, or else the
	// client's from the MCP connection.
	Name string
	// Surface is "web", "mobile web", "desktop app" or "mobile app"; empty
	// where the report does not tell.
	Surface string
	// Version is the desktop app's own version, to its second number; empty
	// for every other surface, where no version in a report says which
	// build of the app ran.
	Version string
	// Told says which field the surface was read from.
	Told string
}

const (
	noName        = "An app that did not say its name"
	surfaceWeb    = "web"
	surfaceMobile = "mobile app"
	surfaceDesk   = "desktop app"
)

// label is the identity as a heading.
func (i identity) label() string {
	switch {
	case i.Surface == "":
		return i.Name + ", surface not known"
	case i.Version == "":
		return i.Name + ", " + i.Surface
	}
	return i.Name + ", " + i.Surface + " " + i.Version
}

// identify reads a saved report's identity.
func identify(saved SavedReport) identity {
	initialized := asMap(saved.Report["initialize"])
	who := identity{Name: noName}
	if name, _ := asMap(initialized["host_info"])["name"].(string); name != "" {
		who.Name = name
	} else if title, _ := saved.Client["title"].(string); title != "" {
		who.Name = title
	} else if name, _ := saved.Client["name"].(string); name != "" {
		who.Name = name
	}
	seen := asMap(saved.Report["client"])
	agent, _ := seen["user_agent"].(string)
	browser := readBrowserAgent(agent)
	platform, _ := asMap(initialized["host_context"])["platform"].(string)
	parent := ""
	if parents, _ := seen["parent_sites"].([]any); len(parents) > 0 {
		// The last is the outermost page: the one the person opened.
		parent, _ = parents[len(parents)-1].(string)
	}
	switch {
	case browser.Shell == shellElectron:
		who.Surface, who.Version = surfaceDesk, twoNumbers(browser.AppVersion)
		who.Told = "the view ran in an Electron shell, by its own user agent"
	case browser.Shell == shellNamed:
		who.Surface, who.Version = surfaceDesk, twoNumbers(browser.AppVersion)
		who.Told = "the view's own user agent names " + browser.App + " beside the browser, as a desktop app's shell does"
	case browser.Shell != "":
		who.Surface = surfaceMobile
		who.Told = "the view ran in " + browser.Shell + ", by its own user agent"
	case platform == "web" || platform == "desktop" || platform == "mobile":
		who.Surface = map[string]string{"web": surfaceWeb, "desktop": surfaceDesk, "mobile": surfaceMobile}[platform]
		who.Told = "the host said its platform is " + platform
	case strings.Contains(parent, ".") && browser.Name != "":
		who.Surface = surfaceWeb
		if browser.Mobile {
			who.Surface = "mobile web"
		}
		who.Told = "the view's frame sat in a page of " + parent
	case browser.Name == "Firefox":
		who.Surface = surfaceWeb
		if browser.Mobile {
			who.Surface = "mobile web"
		}
		who.Told = "the view ran in Firefox"
	case browser.Name != "":
		who.Told = "the view ran in " + browser.reduced() + ", which a browser and a desktop app's web view both report, and neither the host nor the frame said which it was"
	default:
		who.Told = "the report holds nothing that tells the surface"
	}
	return who
}

// The shells of a desktop app: Electron, which names itself, and any other
// shell whose user agent names the app beside the browser.
const (
	shellElectron = "Electron"
	shellNamed    = "a named shell"
)

// A browserAgent is what the results read from a view's navigator.userAgent.
type browserAgent struct {
	// Shell is shellElectron, shellNamed, "an Android web view" or "an iOS
	// web view"; empty for a browser, and for a desktop web view that
	// reports as one.
	Shell string
	// App and AppVersion are the product a desktop app's shell names beside
	// the browser and itself, such as Code 1.106.2.
	App, AppVersion string
	// ShellVersion is Electron's own version.
	ShellVersion string
	// Name and Major are the browser, such as Chrome 142.
	Name, Major string
	// OS is the system's family, without its version.
	OS     string
	Mobile bool
}

var (
	agentComment = regexp.MustCompile(`\([^)]*\)`)
	agentProduct = regexp.MustCompile(`([A-Za-z][A-Za-z0-9_.-]*)/(\d[0-9A-Za-z.]*)`)
	// engineProducts are the products of a user agent that name a browser
	// or its engine, not an app around it.
	engineProducts = map[string]bool{"Mozilla": true, "AppleWebKit": true, "Chrome": true, "Chromium": true, "Electron": true, "Safari": true, "Mobile": true, "Version": true, "Gecko": true, "Firefox": true, "Edg": true, "OPR": true, "CriOS": true, "FxiOS": true, "EdgiOS": true,
		"HeadlessChrome": true, "Vivaldi": true, "YaBrowser": true, "SamsungBrowser": true, "Whale": true, "DuckDuckGo": true, "Ddg": true, "UCBrowser": true, "Brave": true, "Iron": true, "Epiphany": true, "Ubuntu": true, "Fedora": true}
)

// readBrowserAgent reads a browser's user agent.
func readBrowserAgent(agent string) browserAgent {
	var out browserAgent
	if agent == "" {
		return out
	}
	system := agentComment.FindString(agent)
	products := map[string]string{}
	for _, product := range agentProduct.FindAllStringSubmatch(agentComment.ReplaceAllString(agent, " "), -1) {
		if _, twice := products[product[1]]; !twice {
			products[product[1]] = product[2]
		}
		if !engineProducts[product[1]] && out.App == "" {
			out.App, out.AppVersion = product[1], product[2]
		}
	}
	apple := strings.Contains(system, "iPhone") || strings.Contains(system, "iPad")
	switch {
	case strings.Contains(system, "Windows"):
		out.OS = "Windows"
	case strings.Contains(system, "Android"):
		out.OS = "Android"
	case apple:
		out.OS = "iOS"
	case strings.Contains(system, "Mac OS X"), strings.Contains(system, "Macintosh"):
		out.OS = "macOS"
	case strings.Contains(system, "CrOS"):
		out.OS = "ChromeOS"
	case strings.Contains(system, "Linux"), strings.Contains(system, "X11"):
		out.OS = "Linux"
	}
	_, mobile := products["Mobile"]
	out.Mobile = mobile || apple || (out.OS == "Android" && strings.Contains(agent, "Mobile"))
	for _, known := range []struct{ product, name string }{{"Edg", "Edge"}, {"EdgiOS", "Edge"}, {"OPR", "Opera"}, {"Firefox", "Firefox"}, {"FxiOS", "Firefox"}, {"CriOS", "Chrome"}, {"Chrome", "Chrome"}, {"Chromium", "Chromium"}, {"Version", "Safari"}, {"Safari", "Safari"}} {
		if version, ok := products[known.product]; ok {
			major, _, _ := strings.Cut(version, ".")
			out.Name, out.Major = known.name, major
			break
		}
	}
	_, safari := products["Safari"]
	switch {
	case products["Electron"] != "":
		out.Shell, out.ShellVersion = shellElectron, products["Electron"]
	case out.OS == "Android" && strings.Contains(system, "; wv"):
		out.Shell = "an Android web view"
	case apple && !safari:
		out.Shell = "an iOS web view"
		if out.Name == "" {
			out.Name = "WebKit"
		}
	case out.App != "" && !out.Mobile && out.Name != "":
		out.Shell = shellNamed
	}
	if out.Shell != shellElectron && out.Shell != shellNamed {
		out.App, out.AppVersion = "", ""
	}
	return out
}

// reduced is the user agent as the results show it: the browser and its
// first number, the system's family, and the shell. It leaves out the rest,
// which is a person's own build of a browser and a system.
func (u browserAgent) reduced() string {
	if u.Name == "" && u.Shell == "" {
		return ""
	}
	text := u.Name
	if u.Major != "" {
		text += " " + u.Major
	}
	if u.OS != "" {
		text += " on " + u.OS
	}
	switch {
	case u.Shell == shellElectron && u.App != "":
		text += ", in Electron " + twoNumbers(u.ShellVersion) + " as " + u.App + " " + u.AppVersion
	case u.Shell == shellElectron:
		text += ", in Electron " + twoNumbers(u.ShellVersion)
	case u.Shell == shellNamed:
		text += ", as " + u.App + " " + u.AppVersion
	case u.Shell != "":
		text += ", in " + u.Shell
	}
	return strings.TrimSpace(text)
}

// twoNumbers is a version to its second number: 1.106 of 1.106.2.
func twoNumbers(version string) string {
	parts := strings.Split(version, ".")
	if len(parts) > 2 {
		parts = parts[:2]
	}
	return strings.Join(parts, ".")
}
