// Package tap runs an MCP server over stdio between a client and the server,
// passing every message on unchanged and logging it, so a test sees from the
// server's side what a client did: what it declared, which tools it called,
// which resources it read, and what the server answered. A view's own calls
// reach the server the same way, so the log shows them too.
//
// The client is either the process's own stdin and stdout (Run), or a
// connection to a relay that starts one server process per connection, as a
// client starts one per conversation (Listen); the client's end of the relay
// logs with Pass.
package tap

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net"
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
	// Process is the server process's id: a client may start several.
	Process int `json:"process"`
	// From is "client" or "server".
	From string `json:"from"`
	Size int    `json:"size"`
	// Message is the JSON-RPC message, with a large _meta replaced by its size.
	Message json.RawMessage `json:"message"`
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
	if l == nil {
		return
	}
	entry := Entry{Time: time.Now().UTC(), Process: process, From: from, Size: len(line), Message: trimmed(line)}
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

// Listen accepts connections on listener until it is closed, and for each
// starts a server process from start, connected to it through Session, so a
// client gets a process of its own each time it connects. When the server
// exits, its connection is closed, which ends the client's end. A nil log
// logs nothing: the client's end logs the traffic too.
func Listen(listener net.Listener, start func() *exec.Cmd, log *Log) error {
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
			Session(start(), conn, conn, log)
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
