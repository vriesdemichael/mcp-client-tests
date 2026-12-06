// Package tap runs an MCP server over stdio between a client and the server,
// passing every message on unchanged and logging it, so a test sees from the
// server's side what a client did: what it declared, which tools it called,
// which resources it read, and what the server answered. A view's own calls
// reach the server the same way, so the log shows them too.
package tap

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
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

// Run starts command with args, connects it to stdin and stdout, and logs
// every line each side writes to log. It returns the server's exit code.
func Run(command string, args []string, log io.Writer) int {
	server := exec.Command(command, args...)
	server.Stderr = os.Stderr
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
	var mu sync.Mutex
	write := func(from string, line []byte) {
		entry := Entry{Time: time.Now().UTC(), Process: server.Process.Pid, From: from, Size: len(line), Message: trimmed(line)}
		encoded, err := json.Marshal(entry)
		if err != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		_, _ = log.Write(append(encoded, '\n'))
	}
	done := make(chan struct{})
	go func() {
		pass(os.Stdin, toServer, func(line []byte) { write("client", line) })
		_ = toServer.Close()
	}()
	go func() {
		pass(fromServer, os.Stdout, func(line []byte) { write("server", line) })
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
