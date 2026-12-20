package depcheck

import (
	"testing"

	"github.com/celer-pkg/celer/configs"
	"github.com/celer-pkg/celer/context"
)

type stubChecker struct {
	name   string
	called bool
}

func (s *stubChecker) Name() string {
	return s.name
}

func (s *stubChecker) Check(_ context.Context, _ ...configs.Port) error {
	s.called = true
	return nil
}

func TestNewDepCheckRegistersBuiltinCheckers(t *testing.T) {
	check := NewDepCheck()
	for _, name := range []string{conflictCheckerName, circularCheckerName} {
		if _, ok := check.checkers[name]; !ok {
			t.Fatalf("built-in checker %q is not registered", name)
		}
	}
}

func TestDepCheckRegisterCustomChecker(t *testing.T) {
	check := NewDepCheck()
	stub := &stubChecker{name: "custom"}
	if err := check.Register(stub); err != nil {
		t.Fatalf("register custom checker failed: %v", err)
	}
	if err := check.Register(&stubChecker{name: "custom"}); err == nil {
		t.Fatal("registering a duplicate checker name should fail")
	}
	if err := check.check(nil, "custom"); err != nil {
		t.Fatalf("calling custom checker failed: %v", err)
	}
	if !stub.called {
		t.Fatal("custom checker was not invoked")
	}
}

// checkError Convenient checkError function.
func checkError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
