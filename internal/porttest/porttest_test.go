package porttest

import (
	"net"
	"strconv"
	"testing"
)

func TestAddressIsFreeAndOutsideTheSystemsPorts(t *testing.T) {
	t.Parallel()
	address := Address(t)
	_, text, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	if port, err := strconv.Atoi(text); err != nil || port < first || port >= first+ports {
		t.Errorf("got port %s, want one from %d to %d", text, first, first+ports-1)
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatalf("the address cannot be listened at: %v", err)
	}
	_ = listener.Close()
}
