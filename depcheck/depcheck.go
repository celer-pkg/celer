package depcheck

import (
	"fmt"
	"strings"

	"github.com/celer-pkg/celer/configs"
	"github.com/celer-pkg/celer/context"
)

const (
	conflictCheckerName = "conflict"
	circularCheckerName = "circular"
)

// Checker is a pluggable dependency validation interface.
type Checker interface {
	Name() string
	Check(ctx context.Context, ports ...configs.Port) error
}

func NewDepCheck() *depcheck {
	depcheck := &depcheck{
		debugMode: false,
		checkers:  make(map[string]Checker),
	}

	// Register built-in checkers. More checkers can be added with Register.
	must := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	must(depcheck.Register(&conflictChecker{debugMode: depcheck.debugMode}))
	must(depcheck.Register(&circularChecker{}))

	return depcheck
}

type depcheck struct {
	debugMode bool
	checkers  map[string]Checker
}

// Register adds a dependency checker. Checker names must be unique.
func (d *depcheck) Register(checker Checker) error {
	if checker == nil {
		return fmt.Errorf("dependency checker is nil")
	}
	name := strings.TrimSpace(checker.Name())
	if name == "" {
		return fmt.Errorf("dependency checker name is empty")
	}
	if _, exists := d.checkers[name]; exists {
		return fmt.Errorf("dependency checker %q is already registered", name)
	}
	d.checkers[name] = checker
	return nil
}

func (d *depcheck) check(ctx context.Context, checkerName string, ports ...configs.Port) error {
	checker, ok := d.checkers[checkerName]
	if !ok {
		return fmt.Errorf("dependency checker %q is not registered", checkerName)
	}
	return checker.Check(ctx, ports...)
}

// CheckConflict check if the ports have conflicting versions of the same dependency.
func (d *depcheck) CheckConflict(ctx context.Context, ports ...configs.Port) error {
	return d.check(ctx, conflictCheckerName, ports...)
}

// CheckCircular check if the port has circular dependencies.
func (d *depcheck) CheckCircular(ctx context.Context, port configs.Port) error {
	return d.check(ctx, circularCheckerName, port)
}
