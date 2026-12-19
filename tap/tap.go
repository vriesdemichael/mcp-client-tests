// Package tap runs an MCP server over stdio between a client and the server,
// passing every message on unchanged and logging it, so a test sees from the
// server's side what a client did: what it declared, which tools it called,
// which resources it read, and what the server answered. A view's own calls
// reach the server the same way, so the log shows them too.
//
// The client is either the process's own stdin and stdout (Run), or a
// connection to a relay that starts one server process per connection, as a
// client starts one per conversation (Listen); the client's end of the relay
// logs with Pass. The harness's HTTP proxy logs an HTTP server's messages in
// the same format, with HTTP.
package tap

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"time"
)

// MaxKept is the size above which a message's _meta is left out of the log:
// a view's data can run to megabytes, and the log is for what happened.
const MaxKept = 256 << 10

// Entry is one logged message.
type Entry struct {
	Time time.Time `json:"time"`
	// Process is the server process's id for a stdio server: a client may
	// start several. It is 0 for an HTTP server.
	Process int `json:"process"`
	// Session is the MCP session that a message to or from an HTTP server
	// belongs to: the Mcp-Session-Id header of its HTTP request, or, for a
	// request that carried none, such as initialize, the one that the
	// server's answer gave. It is empty for a stdio server, and for an HTTP
	// server that gives no session ids.
	Session string `json:"session,omitempty"`
	// Request is the proxy's number for the HTTP request that a message to
	// or from an HTTP server travelled in, counted from 1. It is 0 for a
	// stdio server.
	Request int `json:"request,omitempty"`
	// From is "client" or "server".
	From string `json:"from"`
	Size int    `json:"size"`
	// Message is the JSON-RPC message, with a large _meta replaced by its size.
	Message json.RawMessage `json:"message"`
}

// Connection names what a message travelled in, as a client sees it: a
// server process for a stdio server, or an MCP session for an HTTP server.
// An HTTP server that gives no session ids tells its clients apart by
// nothing, so all its traffic is one connection.
func (e Entry) Connection() string {
	switch {
	case e.Request == 0:
		return fmt.Sprintf("process %d", e.Process)
	case e.Session != "":
		return "session " + e.Session
	default:
		return "http"
	}
}

// Scope names where a request's id is unique, so that its answer is the
// server's message with the same id in the same scope. The scope is the
// connection, or, for an HTTP server that gives no session ids, the HTTP
// request that carried both the request and its answer.
func (e Entry) Scope() string {
	if e.Request > 0 && e.Session == "" {
		return fmt.Sprintf("request %d", e.Request)
	}
	return e.Connection()
}

// Log writes entries as JSON lines, one at a time, for any number of
// sessions.
type Log struct {
	mu sync.Mutex
	w  io.Writer
}

// NewLog logs to w.
func NewLog(w io.Writer) *Log { return &Log{w: w} }

// Pass copies lines from in to out until in ends or out fails, logging each
// as said by from ("client" or "server") to process before passing it on. A
// nil log logs nothing.
func (l *Log) Pass(process int, from string, in io.Reader, out io.Writer) {
	pass(in, out, func(line []byte) { l.write(process, from, line) })
}

func (l *Log) write(process int, from string, line []byte) {
	l.add(Entry{Process: process, From: from}, line)
}

// HTTP logs one message to or from an HTTP server, as said by from
// ("client" or "server"), which travelled in the HTTP request numbered
// request, in session (empty when the server gives no session ids). A nil
// log logs nothing.
func (l *Log) HTTP(session string, request int, from string, message []byte) {
	l.add(Entry{Session: session, Request: request, From: from}, message)
}

// add logs entry with message as its message, at the time it is called.
func (l *Log) add(entry Entry, message []byte) {
	if l == nil {
		return
	}
	entry.Time, entry.Size, entry.Message = time.Now().UTC(), len(message), trimmed(message)
	encoded, err := json.Marshal(entry)
	if err != nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = l.w.Write(append(encoded, '\n'))
}

// Run starts command with args, connects it to stdin and stdout, and logs
// every line each side writes to log. It returns the server's exit code.
func Run(command string, args []string, log io.Writer) int {
	server := exec.Command(command, args...)
	server.Stderr = os.Stderr
	return Session(server, os.Stdin, os.Stdout, NewLog(log))
}

// Session starts server, passes what in holds to its stdin and its stdout to
// out, logging every line both ways, and returns its exit code once it has
// stopped writing and exited. The end of in ends the server's input, which
// ends an MCP server.
func Session(server *exec.Cmd, in io.Reader, out io.Writer, log *Log) int {
	toServer, err := server.StdinPipe()
	if err != nil {
		return 1
	}
	fromServer, err := server.StdoutPipe()
	if err != nil {
		return 1
	}
	if err := server.Start(); err != nil {
		_, _ = os.Stderr.WriteString("tap: " + err.Error() + "\n")
		return 1
	}
	process := server.Process.Pid
	done := make(chan struct{})
	go func() {
		log.Pass(process, "client", in, toServer)
		_ = toServer.Close()
	}()
	go func() {
		log.Pass(process, "server", fromServer, out)
		// A client gone stops the passing early: what the server still
		// writes is read and dropped, or a server blocked on a full pipe
		// never reads the end of its input, and never exits.
		_, _ = io.Copy(io.Discard, fromServer)
		close(done)
	}()
	<-done
	if err := server.Wait(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode()
		}
		return 1
	}
	return 0
}

// TransportPath is where the relay's end in the server's container says
// which transport it serves, "stdio" or "http", to an HTTP GET. A client's
// container asks before it configures the client.
const TransportPath = "/.clienttests/transport"

// FailedStatus is the HTTP status of the answer at TransportPath when the
// server cannot start. The answer's body is the reason, in one line.
const FailedStatus = http.StatusServiceUnavailable

// transportProbe is how the GET for TransportPath starts on the wire. An
// MCP message starts with "{", so a connection that starts with "G" is not
// a client of the server.
const transportProbe = "GET " + TransportPath

// Listen accepts connections on listener until it is closed, and for each
// starts a server process from start, connected to it through Session, so a
// client gets a process of its own each time it connects. The process starts
// when the client sends its first byte. When the server exits, its
// connection is closed, which ends the client's end. A connection that asks
// for TransportPath is a client's container asking before its run, and is
// no client of the server: it is answered "stdio" when starts returns nil,
// and with FailedStatus and the error's text when the server cannot start
// (Starts). A nil starts checks nothing. A nil log logs nothing: the
// client's end logs the traffic too.
func Listen(listener net.Listener, start func() *exec.Cmd, log *Log, starts func() error) error {
	for {
		conn, err := listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		go func() {
			defer func() { _ = conn.Close() }()
			in := bufio.NewReader(conn)
			first, err := in.Peek(1)
			if err != nil {
				return
			}
			if first[0] == transportProbe[0] {
				if asked, _ := in.Peek(len(transportProbe)); string(asked) == transportProbe {
					// The whole request is read first: a connection closed
					// with unread input is reset, and the answer lost.
					if _, err := http.ReadRequest(in); err != nil {
						return
					}
					status, answer := "200 OK", "stdio"
					if starts != nil {
						if err := starts(); err != nil {
							status, answer = fmt.Sprintf("%d %s", FailedStatus, http.StatusText(FailedStatus)), err.Error()
						}
					}
					_, _ = fmt.Fprintf(conn, "HTTP/1.1 %s\r\nContent-Type: text/plain\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", status, len(answer), answer)
					return
				}
			}
			Session(start(), in, conn, log)
		}()
	}
}

// pass copies lines from in to out, calling seen with each before passing it
// on, so a request is logged before the server can answer it.
func pass(in io.Reader, out io.Writer, seen func([]byte)) {
	reader := bufio.NewReaderSize(in, 1<<20)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			trimmedLine := line
			if trimmedLine[len(trimmedLine)-1] == '\n' {
				trimmedLine = trimmedLine[:len(trimmedLine)-1]
			}
			seen(trimmedLine)
			if _, werr := out.Write(line); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// trimmed is the message, or for a large one the message without the _meta
// of its params or result, which says how large it was instead.
func trimmed(line []byte) json.RawMessage {
	if !json.Valid(line) {
		encoded, _ := json.Marshal(map[string]any{"unparsed": string(line[:min(len(line), 200)])})
		return encoded
	}
	if len(line) <= MaxKept {
		return append(json.RawMessage(nil), line...)
	}
	var message map[string]any
	if json.Unmarshal(line, &message) != nil {
		return json.RawMessage(`{"unparsed":"large"}`)
	}
	for _, key := range []string{"params", "result"} {
		if part, ok := message[key].(map[string]any); ok {
			if meta, ok := part["_meta"]; ok {
				size, _ := json.Marshal(meta)
				part["_meta"] = map[string]any{"_left_out_bytes": len(size)}
			}
		}
	}
	encoded, _ := json.Marshal(message)
	return encoded
}
