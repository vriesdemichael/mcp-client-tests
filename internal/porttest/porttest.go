// Package porttest gives a test an address at which nothing listens.
package porttest

import (
	"math/rand/v2"
	"net"
	"strconv"
	"testing"
)

// The ports that Address picks from. Linux, Windows and macOS each give a
// listener that asks for any port, and an outgoing connection, a port above
// this range.
const (
	first = 20000
	ports = 10000
)

// Address is a loopback address at which nothing listens, and at which a
// test may listen later. A port that the system picked and the test closed
// would not do: the system can give it to another test, in this process or
// another, which then gets the connections meant for nobody.
func Address(t testing.TB) string {
	t.Helper()
	var err error
	for range 100 {
		address := net.JoinHostPort("127.0.0.1", strconv.Itoa(first+rand.IntN(ports))) //nolint:gosec // a port, not a secret
		var listener net.Listener
		if listener, err = net.Listen("tcp", address); err != nil {
			continue
		}
		if err = listener.Close(); err == nil {
			return address
		}
	}
	t.Fatalf("no free port from %d to %d: %v", first, first+ports-1, err)
	return ""
}
