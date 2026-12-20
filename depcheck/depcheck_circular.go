package depcheck

import (
	"fmt"
	"slices"
	"strings"

	"github.com/celer-pkg/celer/configs"
	"github.com/celer-pkg/celer/context"
	"github.com/celer-pkg/celer/internal/errors"
	"github.com/celer-pkg/celer/internal/expr"
)

type visitState uint8

const (
	visitUnvisited visitState = iota
	visitVisiting
	visitDone
)

type circularChecker struct{}

func (c *circularChecker) Name() string {
	return circularCheckerName
}

func (c *circularChecker) Check(ctx context.Context, ports ...configs.Port) error {
	for _, port := range ports {
		state := &circularState{
			ctx:    ctx,
			states: make(map[string]visitState),
			keys:   make([]string, 0),
		}
		if err := state.check(port); err != nil {
			if errors.Is(err, errors.ErrNoMatchedConfigFound) {
				continue
			}
			return err
		}
	}
	return nil
}

type circularState struct {
	ctx    context.Context
	states map[string]visitState
	keys   []string
}

func (s *circularState) check(port configs.Port) error {
	key := s.nodeKey(port)

	switch s.states[key] {
	case visitUnvisited:
		s.states[key] = visitVisiting
		s.keys = append(s.keys, key)
		defer func() {
			s.keys = s.keys[:len(s.keys)-1]
		}()
	case visitVisiting:
		index := slices.Index(s.keys, key)
		start := expr.If(index < 0, 0, index)
		cycle := append(slices.Clone(s.keys[start:]), key)
		message := expr.If(port.DevDep || port.HostDep,
			"circular dev_dependency detected", "circular dependency detected")
		return fmt.Errorf("%s: %s", message, strings.Join(cycle, " -> "))
	case visitDone:
		return nil
	}

	// Check circular dependency of dev_dependencies.
	for _, nameVersion := range port.MatchedConfig.DevDependencies {
		// Same name, version as parent and they are both built with native toolchain, so skip.
		if (port.DevDep || port.HostDep) && port.NameVersion() == nameVersion {
			continue
		}

		var devPort = configs.Port{
			DevDep:  true,
			HostDep: true,
		}
		if err := devPort.Init(s.ctx, nameVersion); err != nil {
			if errors.Is(err, errors.ErrNoMatchedConfigFound) {
				return nil
			}
			return err
		}

		if err := s.check(devPort); err != nil {
			return err
		}
	}

	// Check circular dependency of dependencies.
	for _, nameVersion := range port.MatchedConfig.Dependencies {
		var devPort = configs.Port{
			DevDep:  false,
			HostDep: port.DevDep || port.HostDep,
		}
		if err := devPort.Init(s.ctx, nameVersion); err != nil {
			if errors.Is(err, errors.ErrNoMatchedConfigFound) {
				return nil
			}
			return err
		}

		if err := s.check(devPort); err != nil {
			return err
		}
	}

	s.states[key] = visitDone
	return nil
}

func (s *circularState) nodeKey(port configs.Port) string {
	if port.DevDep || port.HostDep {
		return port.NameVersion() + "[dev]"
	}
	return port.NameVersion()
}
