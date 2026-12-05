package server

import (
	"testing"

	"go.uber.org/goleak"
)

// TestMain runs every test in the package, then fails if any goroutine is
// still running that a test started (a leak): every Player loop, session,
// matchmaker and test client must have finished by then.
//
// Example:
//
//	go test ./internal/server // ... "found unexpected goroutines" if one leaked
func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}
