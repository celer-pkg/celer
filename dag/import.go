package dag

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/celer-pkg/celer/configs"
	"github.com/celer-pkg/celer/context"
	"github.com/celer-pkg/celer/depcheck"
	"github.com/celer-pkg/celer/internal/dirs"
	"github.com/celer-pkg/celer/internal/errors"
	"github.com/celer-pkg/celer/internal/expr"
	"github.com/celer-pkg/celer/internal/git"
	"github.com/celer-pkg/celer/internal/logger"
)

// Import reads an exported dag json and makes the workspace adopt its identity.
func Import(celer *configs.Celer, dagPath string) (*DagInfo, error) {
	dag, err := parseDag(dagPath)
	if err != nil {
		return nil, err
	}

	// Adopt pkgcache first: it is where the celer that exported this schedule lives.
	if dag.PkgCache != nil {
		if dag.PkgCache.Minio != nil {
			if err := celer.SetPkgCacheMinio(
				dag.PkgCache.Minio.Host,
				dag.PkgCache.Minio.AccessKey,
				dag.PkgCache.Minio.SecretKey); err != nil {
				return nil, fmt.Errorf("failed to adopt the minio as pkgcache solution from '%s' -> %w", dagPath, err)
			}
		} else if dag.PkgCache.FS != nil {
			if err := celer.SetPkgCacheFSDir(dag.PkgCache.FS.Dir); err != nil {
				return nil, fmt.Errorf("failed to adopt the fs as pkgcache solution -> %w", err)
			}
		}

		// Adopt the exporter's retention policy.
		if dag.PkgCache.KeepArtifactCount != nil && (dag.PkgCache.Minio != nil || dag.PkgCache.FS != nil) {
			if err := celer.SetPkgCacheKeepArtifactCount(*dag.PkgCache.KeepArtifactCount); err != nil {
				return nil, fmt.Errorf("failed to adopt the artifact keep count from '%s' -> %w", dagPath, err)
			}
		}
	}

	// A schedule is reproducible only with the same version celer that exported it,
	// all binaries are stored in the same pkgcache.
	if dag.CelerVersion != celer.Version() {
		if err := switchToPinnedCeler(celer, dag); err != nil {
			return nil, fmt.Errorf("failed to switch current celer from '%s' to pinned '%s' -> %w",
				celer.Version(), dag.CelerVersion, err)
		}
	} else {
		logger.PrintInfo("Schedule revisions from %s:", dagPath)
		logger.PrintInfo("[%-5s] -> %s", "celer", dag.CelerVersion)
	}

	// Make sure that all scheduled jobs use the same revision of the conf repo and ports repo.
	if err := dag.PinRepo("conf", dirs.ConfDir, dag.ConfRef); err != nil {
		return nil, err
	}
	if err := dag.PinRepo("ports", dirs.PortsDir, dag.PortsRef); err != nil {
		return nil, err
	}

	// Adopt the identity of the schedule, one setter per property.
	if err := celer.SetProject(dag.Project); err != nil {
		return nil, fmt.Errorf("failed to adopt the project from '%s' -> %w", dagPath, err)
	}
	if err := celer.SetPlatform(dag.Platform); err != nil {
		return nil, fmt.Errorf("failed to adopt the platform from '%s' -> %w", dagPath, err)
	}
	if err := celer.SetBuildType(dag.BuildType); err != nil {
		return nil, fmt.Errorf("failed to adopt the build type from '%s' -> %w", dagPath, err)
	}

	// Pin the sources of the schedule.
	schedule := DagInfo{Dag: dag}
	pins := dag.PinSources()
	configs.PinSources(pins)

	// Cache dag's data fields.
	schedule.DagHashes = dag.DagHashs()
	schedule.DagCached = dag.DagCached()

	logger.PrintInfo("pinned %d source revisions from %s", len(pins), dagPath)
	return &schedule, nil
}

type DagInfo struct {
	Dag       *Dag
	DagHashes map[string]string // nameVersion -> hash
	DagCached map[string]bool   // nameVersion -> bool
}

// Expectation is what an exported schedule requires of one node.
type Expectation struct {
	DagPath      string // Dag file path of the schedule, empty for a plain `celer install <port>`.
	BuildHash    string // It's the hash the schedule recorded, empty for a node it only reports as cached.
	Banner       bool   // Prints the per-port install header; one node per job wants it.
	SkipDepCheck bool   // Skips the circular and version conflict checks.
}

// Install installs one port and returns where it came from.
func Install(ctx context.Context, nameVersion string, devDep bool, options configs.InstallOptions, expect Expectation) (string, error) {
	if expect.Banner {
		platformName := expr.If(ctx.Platform().GetName() != "", ctx.Platform().GetName(), "native")

		// Display install header.
		logger.Println(logger.Title, "===========================================================================")
		logger.Printf(logger.Title, "🚀 start to install %s\n", nameVersion)
		logger.Printf(logger.Title, "📌 platform: %s\n", platformName)
		logger.Printf(logger.Title, "📌 project: %s\n", ctx.Project().GetName())
		logger.Printf(logger.Title, "📌 build_type: %s\n", ctx.BuildType())
		logger.Println(logger.Title, "===========================================================================")
	}

	// Init the port.
	var port = configs.Port{
		DevDep: devDep,
	}
	if err := port.Init(ctx, nameVersion); err != nil {
		if errors.Is(err, errors.ErrPortNotFound) {
			err := fmt.Errorf("port %s is not yet available - consider adding it now ?", nameVersion)
			return "", logger.PrintError(err, "failed to install %s", nameVersion)
		}
		return "", logger.PrintError(err, "failed to init %s", nameVersion)
	}

	// Check circular dependence and version conflict. A schedule's graph was checked
	// where it was exported, so an apply run skips this for every one of its nodes.
	if !expect.SkipDepCheck {
		checker := depcheck.NewDepCheck()
		if err := checker.CheckCircular(ctx, port); err != nil {
			return "", logger.PrintError(err, "failed to check circular dependence.")
		}
		if err := checker.CheckConflict(ctx, port); err != nil {
			return "", logger.PrintError(err, "failed to check version conflict.")
		}
	}

	// With a schedule the expected build hash of this node is known up front: a
	// mismatch means the schedule no longer describes this workspace, so report it
	// instead of silently building a different revision.
	if expect.BuildHash != "" {
		buildhash, err := port.BuildHash()
		if err != nil {
			return "", logger.PrintError(err, "failed to calculate the build hash of %s", nameVersion)
		}
		if buildhash != expect.BuildHash {
			reportMismatch(ctx, port, expect.BuildHash)
			msg := fmt.Errorf("build hash mismatch: '%s' expects '%s' but this workspace computes '%s'", expect.DagPath, expect.BuildHash, buildhash)
			return "", logger.PrintError(msg, "failed to install '%s'", nameVersion)
		}
	}

	fromWhere, err := port.Install(options)
	if err != nil {
		return "", logger.PrintError(err, "failed to install %s", nameVersion)
	}

	if port.MatchedConfig.BuildSystem == "nobuild" {
		logger.PrintSuccess("%s is not installed, because it's a nobuild port.", nameVersion)
	} else {
		// An explicitly requested path that could not serve this port is a failure:
		// the default chain is the only mode that may fall back to another path.
		if options.Prefer != "" && fromWhere == "" {
			return "", logger.PrintError(fmt.Errorf("%s is not available in %s", nameVersion, preferName(options.Prefer)),
				"failed to install %s", nameVersion)
		}

		if fromWhere != "" {
			if port.DevDep {
				logger.PrintSuccess("install %s from %s as dev successfully.", nameVersion, fromWhere)
			} else {
				logger.PrintSuccess("install %s from %s successfully.", nameVersion, fromWhere)
			}
		} else {
			if port.DevDep {
				logger.PrintSuccess("install %s as dev successfully.", nameVersion)
			} else {
				logger.PrintSuccess("install %s successfully.", nameVersion)
			}
		}
	}

	return fromWhere, nil
}

// parseDag reads a DAG written by Export.
func parseDag(dagPath string) (*Dag, error) {
	bytes, err := os.ReadFile(dagPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s -> %w", dagPath, err)
	}

	var dag Dag
	if err := json.Unmarshal(bytes, &dag); err != nil {
		return nil, fmt.Errorf("failed to parse %s -> %w", dagPath, err)
	}

	return &dag, nil
}

func switchToPinnedCeler(celer *configs.Celer, dag *Dag) error {
	pkgcache := celer.PkgCache()
	if pkgcache == nil || pkgcache.GetClientCache() == nil {
		return fmt.Errorf("no pkgcache binary cache is configured, so celer %s cannot be restored", dag.CelerVersion)
	}

	binaryPath, err := pkgcache.GetClientCache().Restore(dag.CelerVersion)
	if err != nil {
		return fmt.Errorf("failed to restore celer %s from pkgcache -> %w", dag.CelerVersion, err)
	}

	logger.PrintHint("[%-5s] -> %s (restored from pkgcache, taking over with '%s')", "celer", dag.CelerVersion, binaryPath)
	return reExecSelf(binaryPath)
}

// preferName names a strict install path the way --prefer takes it.
func preferName(prefer configs.InstallPrefer) string {
	switch prefer {
	case configs.PreferSource:
		return "source"
	case configs.PreferPackage:
		return "package"
	case configs.PreferPkgCache:
		return "pkgcache"
	case configs.PreferDevCache:
		return "devcache"
	default:
		return ""
	}
}

// reportMismatch explains a build hash mismatch by comparing two build meta data content with `git diff`.
func reportMismatch(ctx context.Context, port configs.Port, buildHash string) {
	localText, err := port.BuildMeta()
	if err != nil {
		logger.PrintWarning("Failed to collect the build meta of %s -> %s.", port.NameVersion(), err)
		return
	}

	scheduled, err := scheduledMeta(ctx, port.NameVersion(), buildHash)
	if err != nil {
		logger.PrintWarning("No meta file found in pkgcache for '%s' -> %s.", port.NameVersion(), err)
		return
	}

	if err := git.PrintDiff(scheduled, []byte(localText)); err != nil {
		logger.PrintWarning("Failed to diff the build meta of %s -> %s.", port.NameVersion(), err)
	}
}

// scheduledMeta returns the meta the schedule was exported from, as carried by the
// node's artifact in pkgcache. When it is not available, missing says why.
func scheduledMeta(ctx context.Context, nameVersion, buildHash string) ([]byte, error) {
	if buildHash == "" {
		return nil, fmt.Errorf("the schedule records no build hash")
	}
	if ctx.Offline() {
		return nil, fmt.Errorf("pkgcache is offline here")
	}
	pkgCache := ctx.PkgCache()
	if pkgCache == nil || pkgCache.GetArtifactCache() == nil {
		return nil, fmt.Errorf("pkgcache is not configured here")
	}

	metaBytes, found, err := pkgCache.GetArtifactCache().ReadMeta(nameVersion, buildHash)
	switch {
	case err != nil:
		return nil, fmt.Errorf("failed to read it from pkgcache -> %s", err)
	case !found:
		return nil, fmt.Errorf("pkgcache has no artifact of %s under the schedule's build hash", nameVersion)
	}
	return metaBytes, nil
}
