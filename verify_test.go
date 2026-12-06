package main

import "testing"

func TestSameStatusComparesStatusesOnly(t *testing.T) {
	t.Parallel()
	if !sameStatus([]string{"works: diagnose_check x11", "works: diagnose_check x12"}) {
		t.Error("two values of one status counted as different statuses")
	}
	if sameStatus([]string{"untested", "works: inline"}) {
		t.Error("untested and works counted as one status")
	}
}
