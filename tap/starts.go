package tap

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"time"
)

// startProbe is the request Starts sends: an MCP server answers initialize
// whatever else it needs, and one that knows no such version still answers,
// with an error.
const startProbe = `{"jsonrpc":"2.0","id":"clienttests-start","method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"clienttests","version":"0"}}}`

// Starts starts server once, before any client does, and reports why it
// cannot serve one: its command cannot be started, it exits before it
// answers, or it answers nothing within limit. It sends the server
// initialize and takes any JSON-RPC message back, a result or an error, as
// a server that started; a line that is no JSON object, such as a banner, is
// passed over. Then it ends the server's input, as a client that goes does.
// Nothing of this is logged: no client was there.
func Starts(server *exec.Cmd, limit time.Duration) error {
	stderr := &lastLine{}
	if server.Stderr != nil {
		server.Stderr = io.MultiWriter(server.Stderr, stderr)
	} else {
		server.Stderr = stderr
	}
	toServer, err := server.StdinPipe()
	if err != nil {
		return err
	}
	fromServer, err := server.StdoutPipe()
	if err != nil {
		return err
	}
	if err := server.Start(); err != nil {
		return fmt.Errorf("its command cannot be started: %w", err)
	}
	answered := make(chan bool, 1)
	read := make(chan struct{})
	go func() {
		defer close(read)
		// A server that has gone takes no input; its exit says so below.
		_, _ = io.WriteString(toServer, startProbe+"\n")
		reader := bufio.NewReaderSize(fromServer, 1<<20)
		for {
			line, err := reader.ReadBytes('\n')
			var message map[string]json.RawMessage
			if json.Unmarshal(line, &message) == nil && message != nil {
				answered <- true
				_ = toServer.Close()
				// What the server still writes is read and dropped, so that
				// it reaches the end of its input and exits.
				_, _ = io.Copy(io.Discard, reader)
				return
			}
			if err != nil {
				answered <- false
				return
			}
		}
	}()
	// stop collects the server once its output is read to the end, and
	// ends a server that has not ended by itself when after fires.
	stop := func(after <-chan time.Time) error {
		select {
		case <-read:
		case <-after:
			_ = server.Process.Kill()
			<-read
		}
		return server.Wait()
	}
	deadline := time.NewTimer(limit)
	defer deadline.Stop()
	select {
	case ok := <-answered:
		if ok {
			// No client of the run is this server's: it is left to end at
			// the end of its input, behind the run's back.
			go func() { _ = stop(time.After(limit)) }()
			return nil
		}
		return fmt.Errorf("its command %s before it answered initialize%s", ended(stop(deadline.C)), stderr.said())
	case <-deadline.C:
		now := make(chan time.Time)
		close(now)
		_ = stop(now)
		return fmt.Errorf("%w within %s%s", ErrNoAnswer, limit, stderr.said())
	}
}

// ended says how a process ended, from what Wait returned.
func ended(err error) string {
	var exit *exec.ExitError
	switch {
	case err == nil:
		return "exited with 0"
	case errors.As(err, &exit) && exit.ExitCode() >= 0:
		return fmt.Sprintf("exited with %d", exit.ExitCode())
	default:
		return "ended (" + err.Error() + ")"
	}
}

// lastLine keeps the last line written to it that holds anything, cut to
// 300 bytes: what a server said of why it stopped.
type lastLine struct {
	mu      sync.Mutex
	line    []byte
	current []byte
}

func (l *lastLine) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, b := range p {
		switch {
		case b == '\n':
			if len(bytes.TrimSpace(l.current)) > 0 {
				l.line = append(l.line[:0], l.current...)
			}
			l.current = l.current[:0]
		case len(l.current) < 300:
			l.current = append(l.current, b)
		}
	}
	return len(p), nil
}

// said is "; its error output ends with: <line>", or nothing when the
// server wrote none.
func (l *lastLine) said() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	line := l.line
	if len(bytes.TrimSpace(l.current)) > 0 {
		line = l.current
	}
	if line = bytes.TrimSpace(line); len(line) == 0 {
		return ""
	}
	return "; its error output ends with: " + string(line)
}

// ErrNoAnswer is in the error of Starts for a server that ran until the
// limit and answered nothing.
var ErrNoAnswer = errors.New("its command did not answer initialize")
