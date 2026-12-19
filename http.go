package main

// An HTTP server behind the proxy (ADR-003). The mcp.json entry gives the
// server's URL and the headers it needs. `clienttests host`, in the server's
// container, passes each request on to that URL with those headers, so a
// credential in them stays in the server's container. `clienttests client`,
// in the client's container, asks the relay's address which transport it
// serves; for HTTP it runs a second proxy on the container's loopback, which
// the client is configured with as an ordinary HTTP server, and which logs
// every message to the run's tap.jsonl before passing it on to the host.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/proxy"
	"github.com/vriesdemichael/mcp-client-tests/tap"
)

const (
	// endpointPath is the MCP endpoint's path on both proxies; the host's
	// passes a request for it on to the entry's URL.
	endpointPath = "/mcp"
	// clientProxyAddress is where the proxy in a client's container listens.
	clientProxyAddress = "127.0.0.1:18090"
	// serverFile tells a driver how to configure its client: {"type":"stdio"}
	// for `clienttests serve`, or {"type":"http","url":...} for the proxy.
	serverFile = mounted + "/server.json"
)

// servesHTTP reports whether the entry is an HTTP server's, and refuses the
// HTTP+SSE transport, which the harness does not proxy.
func servesHTTP(server mcpServer) (bool, error) {
	switch strings.ToLower(server.Type) {
	case "sse":
		return false, errors.New(`the entry's type is "sse", the HTTP+SSE transport, which the harness's proxy does not pass on; serve Streamable HTTP and give type "http"`)
	case "", "stdio":
		if server.URL == "" {
			return false, nil
		}
		if server.Type == "stdio" {
			return false, errors.New(`the entry's type is "stdio" but it gives a URL`)
		}
	case "http", "streamable-http", "streamablehttp":
		if server.URL == "" {
			return false, fmt.Errorf("the entry's type is %q but it gives no url", server.Type)
		}
	default:
		return false, fmt.Errorf("the entry's type %q is not stdio or http", server.Type)
	}
	if server.Command != "" {
		return false, errors.New("the entry gives both a command and a URL")
	}
	return true, nil
}

// httpTarget is an HTTP server as the host's proxy reaches it.
type httpTarget struct {
	url     *url.URL
	headers http.Header
}

// targetOf is the entry's URL and headers, with ${NAME} filled from lookup.
func targetOf(server mcpServer, lookup func(string) (string, bool)) (*httpTarget, error) {
	raw, err := expandEnv(server.URL, lookup)
	if err != nil {
		return nil, fmt.Errorf("url: %w", err)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("url: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" || parsed.Host == "" {
		return nil, fmt.Errorf("url %s is not an http or https URL", parsed.Redacted())
	}
	headers := http.Header{}
	for name, value := range server.Headers {
		expanded, err := expandEnv(value, lookup)
		if err != nil {
			return nil, fmt.Errorf("headers %s: %w", name, err)
		}
		headers.Set(name, expanded)
	}
	return &httpTarget{url: parsed, headers: headers}, nil
}

// serveHostProxy is the host's end for an HTTP server: it says "http" at
// tap.TransportPath and passes every other request on to the server. A nil
// log logs nothing: the client's end logs the traffic too. When starts is
// given and returns an error, the server is not there, and the answer at
// tap.TransportPath is tap.FailedStatus with the error's text.
func serveHostProxy(listener net.Listener, target *httpTarget, log *tap.Log, starts func() error) error {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+tap.TransportPath, func(w http.ResponseWriter, _ *http.Request) {
		if starts != nil {
			if err := starts(); err != nil {
				http.Error(w, err.Error(), tap.FailedStatus)
				return
			}
		}
		_, _ = io.WriteString(w, "http")
	})
	mux.Handle("/", proxy.New(target.url, endpointPath, target.headers, log, relayDialFor))
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// listens reports whether something listens at target's host within
// waitFor: an HTTP server that started. The server is sent nothing.
func listens(target *url.URL, waitFor time.Duration) error {
	address := target.Host
	if target.Port() == "" {
		port := "80"
		if target.Scheme == "https" {
			port = "443"
		}
		address = net.JoinHostPort(target.Hostname(), port)
	}
	deadline := time.Now().Add(waitFor)
	for {
		conn, err := net.DialTimeout("tcp", address, 5*time.Second)
		if err == nil {
			return conn.Close()
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("nothing listened at %s within %s: %w", address, waitFor, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// askTransport asks the relay at address which transport it serves,
// "stdio" or "http", waiting for it to listen until waitFor has passed. The
// relay answers once it knows whether the server started, which it finds
// out within startFor, and when the server did not, the error is the
// relay's reason.
func askTransport(address string, waitFor time.Duration) (string, error) {
	client := &http.Client{Timeout: startFor + 15*time.Second, Transport: &http.Transport{Proxy: nil}}
	deadline := time.Now().Add(waitFor)
	for {
		response, err := client.Get("http://" + address + tap.TransportPath) //nolint:gosec // the relay the run names
		if err == nil {
			body, readErr := io.ReadAll(io.LimitReader(response.Body, 4096))
			_ = response.Body.Close()
			transport := strings.TrimSpace(string(body))
			if readErr == nil && response.StatusCode == http.StatusOK && (transport == "stdio" || transport == "http") {
				return transport, nil
			}
			if readErr == nil && response.StatusCode == tap.FailedStatus && transport != "" {
				return "", fmt.Errorf("%s; no scenario ran", transport)
			}
			return "", fmt.Errorf("the relay at %s answered %s %q when asked its transport: is it clienttests host from the same release?", address, response.Status, transport)
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("nothing at the relay's address %s said which transport it serves within %s: %w", address, waitFor, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// connectServer has the client reach the server as the relay at address
// serves it, and writes what the driver configures the client with to dir,
// as serverFile. For HTTP it starts the proxy on listen, such as
// clientProxyAddress, logging to logPath, which serves until stop is called
// or the process ends.
func connectServer(address, listen, dir, logPath string) (stop func(), err error) {
	transport, err := askTransport(address, relayDialFor)
	if err != nil {
		return nil, err
	}
	stop = func() {}
	config := map[string]string{"type": transport}
	if transport == "http" {
		file, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644) //nolint:gosec // the run's own log
		if err != nil {
			return nil, err
		}
		listener, err := net.Listen("tcp", listen)
		if err != nil {
			_ = file.Close()
			return nil, err
		}
		relay := &url.URL{Scheme: "http", Host: address, Path: endpointPath}
		server := &http.Server{Handler: proxy.New(relay, endpointPath, nil, tap.NewLog(file), relayDialFor), ReadHeaderTimeout: 10 * time.Second}
		go func() { _ = server.Serve(listener) }()
		stop = func() {
			_ = server.Close()
			_ = file.Close()
		}
		config["url"] = "http://" + listener.Addr().String() + endpointPath
	}
	encoded, err := json.Marshal(config)
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, filepath.Base(serverFile)), append(encoded, '\n'), 0o644) //nolint:gosec // read by the driver
	}
	if err != nil {
		stop()
		return nil, err
	}
	return stop, nil
}
