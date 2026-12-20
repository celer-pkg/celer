package depcheck

import (
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/celer-pkg/celer/configs"
	"github.com/celer-pkg/celer/context"
	"github.com/celer-pkg/celer/internal/errors"
	"github.com/celer-pkg/celer/internal/expr"
)

type versionInfo struct {
	parent  string
	version string
	devDep  bool
	hostDev bool
}

type conflictChecker struct {
	debugMode bool
}

func (c *conflictChecker) Name() string {
	return conflictCheckerName
}

type conflictState struct {
	ctx          context.Context
	versionInfos map[string][]versionInfo
	visited      map[string]bool
	debugMode    bool
}

func (s *conflictState) log(format string, v ...any) {
	if s.debugMode {
		log.Printf(format, v...)
	}
}

func (c *conflictChecker) Check(ctx context.Context, ports ...configs.Port) error {
	state := &conflictState{
		ctx:          ctx,
		versionInfos: make(map[string][]versionInfo),
		visited:      make(map[string]bool),
		debugMode:    c.debugMode,
	}

	// Collect version info of ports.
	for _, port := range ports {
		// Update cached version infos or add new version info.
		newVersionInfo := versionInfo{
			version: port.Version,
			parent:  ctx.Project().GetName(),
			devDep:  port.DevDep,
			hostDev: port.DevDep || port.HostDep,
		}
		if infos, ok := state.versionInfos[port.Name]; ok {
			// Check if the version is already defined. If so, we can skip it.
			contains := slices.ContainsFunc(infos, func(info versionInfo) bool {
				return info.version == port.Version
			})
			if !contains {
				state.versionInfos[port.Name] = append(state.versionInfos[port.Name], newVersionInfo)
			}
		} else {
			state.versionInfos[port.Name] = []versionInfo{newVersionInfo}
		}

		if err := state.collectPortsInfos(port.NameVersion(), port.DevDep || port.HostDep); err != nil {
			if errors.Is(err, errors.ErrNoMatchedConfigFound) {
				return nil
			}
			return err
		}
	}

	// Print version conflicts info if exist.
	var summaries []string
	for portName, conflicted := range state.versionInfos {
		if len(conflicted) > 1 {
			var conflicts []string
			for _, info := range conflicted {
				nameVersion := fmt.Sprintf("%s@%s", portName, info.version)
				format := expr.If(info.devDep || info.hostDev, "%s is defined as dev in %s", "%s is defined in %s")
				conflicts = append(conflicts, fmt.Sprintf(format, nameVersion, info.parent))
			}

			summaries = append(summaries, strings.Join(conflicts, ", "))
		}
	}
	if len(summaries) > 0 {
		return fmt.Errorf("conflicting versions of ports detected -> %s", strings.Join(summaries, "\n"))
	}

	return nil
}

func (s *conflictState) collectPortsInfos(nameVersion string, native bool) error {
	// Skip already-visited ports to avoid re-traversing the same subtree from different parents.
	key := nameVersion + "|" + fmt.Sprint(native)
	if s.visited[key] {
		return nil
	}
	s.visited[key] = true

	var port = configs.Port{DevDep: native}
	if err := port.Init(s.ctx, nameVersion); err != nil {
		return err
	}

	matchedConfig := port.MatchedConfig

	// Collect dev_dependency ports.
	for _, nameVersion := range matchedConfig.DevDependencies {
		// Same name, version as parent and they are both built with native toolchain, so skip.
		if (port.DevDep || port.HostDep) && port.NameVersion() == nameVersion {
			s.log("skip self %s", nameVersion)
			continue
		}

		var devDepPort = configs.Port{
			DevDep:  true,
			HostDep: port.DevDep,
		}
		if err := devDepPort.Init(s.ctx, nameVersion); err != nil {
			return err
		}

		newVersionInfo := versionInfo{
			version: devDepPort.Version,
			parent:  port.NameVersion(),
			devDep:  true,
			hostDev: port.DevDep,
		}
		if infos, ok := s.versionInfos[devDepPort.Name]; ok {
			contains := slices.ContainsFunc(infos, func(info versionInfo) bool {
				return info.version == devDepPort.Version
			})
			if !contains {
				s.versionInfos[devDepPort.Name] = append(s.versionInfos[devDepPort.Name], newVersionInfo)
				if err := s.collectPortsInfos(nameVersion, true); err != nil {
					return err
				}
			}
		} else {
			s.versionInfos[devDepPort.Name] = []versionInfo{newVersionInfo}
			if err := s.collectPortsInfos(nameVersion, true); err != nil {
				return err
			}
		}
	}

	// Collect dependency ports.
	for _, nameVersion := range matchedConfig.Dependencies {
		// Init port to check if can locate the port.
		var depPort = configs.Port{
			DevDep:  false,
			HostDep: port.DevDep,
		}
		if err := depPort.Init(s.ctx, nameVersion); err != nil {
			return err
		}

		newVersionInfo := versionInfo{
			version: depPort.Version,
			parent:  port.NameVersion(),
			devDep:  false,
			hostDev: port.DevDep,
		}

		if infos, ok := s.versionInfos[depPort.Name]; ok {
			// Check if the version is already defined. If so, we can skip it.
			contains := slices.ContainsFunc(infos, func(info versionInfo) bool {
				return info.version == depPort.Version
			})
			if !contains {
				s.versionInfos[depPort.Name] = append(s.versionInfos[depPort.Name], newVersionInfo)
			}
			if err := s.collectPortsInfos(nameVersion, false); err != nil {
				return err
			}
		} else {
			s.versionInfos[depPort.Name] = []versionInfo{newVersionInfo}
			if err := s.collectPortsInfos(nameVersion, false); err != nil {
				return err
			}
		}
	}

	return nil
}
