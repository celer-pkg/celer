package cmds

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/celer-pkg/celer/buildtools"
	"github.com/celer-pkg/celer/configs"
	"github.com/celer-pkg/celer/dag"
	"github.com/celer-pkg/celer/depcheck"
	"github.com/celer-pkg/celer/internal/dirs"
	"github.com/celer-pkg/celer/internal/expr"
	"github.com/celer-pkg/celer/internal/logger"
	"github.com/celer-pkg/celer/internal/refs"
	"github.com/celer-pkg/celer/snapshot"

	"github.com/spf13/cobra"
)

type DeployCmd struct {
	Celer        *configs.Celer
	Force        bool
	SnapshotPath string
	strip        bool
	exportDag    string
	applyDag     string
	dryRun       bool

	dagInfo *dag.DagInfo
}

func (d *DeployCmd) Command(celer *configs.Celer) *cobra.Command {
	d.Celer = celer
	command := &cobra.Command{
		Use:   "deploy",
		Short: "Deploy with selected platform and project.",
		Long: `Deploy builds and installs all packages defined in the current project.

After successful deployment, you can optionally export a snapshot
for reproducible builds using the --snapshot flag, and you can also
strip installed binaries and libraies with --strip.

A build schedule exported by --export-dag can be applied here with --apply-dag: the
workspace then takes the schedule's identity, its pinned conf and source revisions and
its build hashes, and installs exactly the nodes the schedule names, from pkgcache.

Examples:
  celer deploy --force                     # Force deploy and ignore installed
  celer deploy --snapshot=${filepath}      # Initialize with conf repo
  celer deploy --strip                     # Strip installed binaries and libraries
  celer deploy --export-dag=dag.json       # Export the build DAG instead of deploying
  celer deploy --apply-dag=dag.json        # Collect the nodes of that DAG from pkgcache
  celer deploy --dryrun                    # Fetch sources and build tools only, no compile`,
		Args: d.validateArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			// A schedule is read before celer is initialized.
			if d.applyDag != "" {
				dagInfo, err := dag.Import(d.Celer, d.applyDag)
				if err != nil {
					return logger.PrintError(err, "failed to read the build schedule %s.", d.applyDag)
				}
				d.dagInfo = dagInfo
			}

			if err := d.Celer.Init(); err != nil {
				return logger.PrintError(err, "failed to init celer.")
			}

			platformName := expr.If(d.Celer.Platform().GetName() != "", d.Celer.Platform().GetName(), "native")
			projectName := d.Celer.Project().GetName()
			buildType := d.Celer.BuildType()

			// Display deployment header.
			logger.Println(logger.Title, "=======================================================================")
			logger.Printf(logger.Title, "🚀 start to %s: %s\n", d.action(), d.applyDag)
			logger.Printf(logger.Title, "📌 platform: %s\n", platformName)
			logger.Printf(logger.Title, "📌 project: %s\n", projectName)
			logger.Printf(logger.Title, "📌 build_type: %s\n", buildType)
			logger.Println(logger.Title, "=======================================================================")

			if d.dagInfo != nil {
				if err := d.collectArtifacts(); err != nil {
					return logger.PrintError(err, "failed to apply the build schedule %s.", d.applyDag)
				}
				if d.strip {
					if err := d.Celer.Strip(); err != nil {
						return logger.PrintError(err, "failed to strip the collected tree.")
					}
				}
			} else {
				// Check circular dependency and version conflict.
				if err := d.checkProject(); err != nil {
					return logger.PrintError(err, "failed to check circular dependency and version conflict.")
				}

				// Resolve all dependency refs. Third-party sources are materialized here
				// (pkgcache restore first, clone only on a miss) so their configured refs
				// can be resolved locally instead of querying the remote. This also
				// applies to --export-dag, which pins the same commit hashes.
				if err := buildtools.CheckTools(d.Celer, "git"); err != nil {
					return logger.PrintError(err, "failed to check build tool: git")
				}
				if err := d.resolveAllRefs(); err != nil {
					return logger.PrintError(err, "failed to resolve refs.")
				}

				// Export the build DAG of the project instead of deploying it: the
				// orchestrator of a distributed build schedules one job per node
				// from this file.
				if d.exportDag != "" {
					if d.Celer.Project().GetName() == "" {
						err := errors.New("cannot read ports of current project")
						return logger.PrintError(err, "no project has been configured in celer.toml")
					}

					roots := d.Celer.Project().GetPorts()
					if len(roots) == 0 {
						err := errors.New("cannot read ports of current project")
						return logger.PrintError(err, "no port has been configured in project %q", d.Celer.GetProjectName())
					}
					return dag.Export(d.Celer, roots, d.Force, d.exportDag)
				}

				if err := d.Celer.Deploy(d.Force, d.strip, d.dryRun); err != nil {
					return logger.PrintError(err, "failed to deploy celer.")
				}
			}

			if d.dryRun {
				logger.PrintSuccess("%s is prepared for offline build.", projectName)
				return nil
			}

			// Export snapshot if requested.
			if d.SnapshotPath != "" {
				if err := snapshot.Export(d.Celer, d.SnapshotPath); err != nil {
					return fmt.Errorf("failed to export snapshot -> %w", err)
				}
			}

			logger.PrintSuccess("%s has been successfully %s.", projectName, expr.If(d.dagInfo != nil, "applied", "deployed"))
			return nil
		},
		ValidArgsFunction: d.Completion,
	}

	flags := command.Flags()
	flags.StringVar(&d.SnapshotPath, "snapshot", "", "Export workspace snapshot after successfully deployed.")
	flags.BoolVarP(&d.Force, "force", "f", false, "Force deploy or export dag without any cache.")
	flags.BoolVarP(&d.strip, "strip", "", false, "Build runtime stripped tree under workspace/stripped (same as celer strip).")
	flags.StringVar(&d.exportDag, "export-dag", "", "Export the build DAG of the project as JSON to <file>.")
	flags.StringVar(&d.applyDag, "apply-dag", "", "Install the nodes of a build DAG exported by --export-dag.")
	flags.BoolVar(&d.dryRun, "dryrun", false, "Download all sources and build tools without compiling, for offline delivery.")

	// Silence cobra's error and usage output to avoid duplicate messages.
	command.SilenceErrors = true
	command.SilenceUsage = true
	return command
}

func (d *DeployCmd) action() string {
	switch {
	case d.dryRun:
		return "prepare offline"
	case d.dagInfo != nil:
		return "apply dag"
	case d.exportDag != "":
		return "export dag"
	default:
		return "deploy"
	}
}

// collectArtifacts installs every node the schedule names, plus the ones pkgcache
// already had, and reports where each one came from. Applying the schedule (its
// identity and pins) happened in dag.Import; this is the part that fills the workspace.
func (d *DeployCmd) collectArtifacts() error {
	// Set prefer as 'pkgcache' to make sure all artifacts can be retrieved from pkgcache.
	options := configs.InstallOptions{Prefer: configs.PreferPkgCache}

	nodes := d.dagInfo.Dag.ApplyNodes()
	fromPkgCache := 0
	var local []string

	for _, nameVersion := range nodes {
		fromWhere, err := dag.Install(d.Celer, nameVersion, false, options, dag.Expectation{
			DagPath:      d.applyDag,
			BuildHash:    d.dagInfo.DagHashes[nameVersion],
			SkipDepCheck: true,
		})
		if err != nil {
			return err
		}

		if fromWhere == "pkgcache" {
			fromPkgCache++
			continue
		}

		local = append(local, fmt.Sprintf("%s (%s)", nameVersion, expr.If(fromWhere != "", fromWhere, "not installed")))
	}

	if len(local) > 0 {
		logger.PrintWarning("%d of %d nodes did not come from pkgcache: %s.", len(local), len(nodes), strings.Join(local, ", "))
	}
	if devHost := len(d.dagInfo.Dag.LocalNodes); devHost > 0 {
		logger.PrintInfo("%d dev/host nodes are built locally by every machine and are never part of the shared pkgcache.", devHost)
	}

	logger.PrintSuccess("applied %s: %d nodes, %d from pkgcache, %d from the local build.",
		d.applyDag, len(nodes), fromPkgCache, len(local))
	return nil
}

func (d *DeployCmd) validateArgs(cmd *cobra.Command, args []string) error {
	if err := cobra.NoArgs(cmd, args); err != nil {
		return err
	}

	if cmd.Flags().Changed("snapshot") {
		snapshotPath, err := cmd.Flags().GetString("snapshot")
		if err != nil {
			return err
		}

		snapshotPath = strings.TrimSpace(snapshotPath)
		if snapshotPath == "" {
			return fmt.Errorf("--snapshot requires a non-empty path")
		}

		d.SnapshotPath = filepath.Clean(snapshotPath)
	}

	if cmd.Flags().Changed("export-dag") {
		dagPath, err := cmd.Flags().GetString("export-dag")
		if err != nil {
			return err
		}

		dagPath = strings.TrimSpace(dagPath)
		if dagPath == "" {
			return fmt.Errorf("--export-dag requires a non-empty path")
		}

		d.exportDag = filepath.Clean(dagPath)
	}

	if cmd.Flags().Changed("apply-dag") {
		dagPath, err := cmd.Flags().GetString("apply-dag")
		if err != nil {
			return err
		}

		dagPath = strings.TrimSpace(dagPath)
		if dagPath == "" {
			return fmt.Errorf("--apply-dag requires a non-empty path")
		}

		d.applyDag = filepath.Clean(dagPath)
	}

	if d.exportDag != "" && d.applyDag != "" {
		return fmt.Errorf("--export-dag and --apply-dag are mutually exclusive")
	}

	if d.applyDag != "" && d.Force {
		return fmt.Errorf("--apply-dag installs the schedule as it is, so it cannot be combined with --force")
	}

	if d.dryRun {
		switch {
		case d.strip:
			return fmt.Errorf("--dryrun cannot be combined with --strip")
		case d.SnapshotPath != "":
			return fmt.Errorf("--dryrun cannot be combined with --snapshot")
		case d.exportDag != "":
			return fmt.Errorf("--dryrun cannot be combined with --export-dag")
		case d.applyDag != "":
			return fmt.Errorf("--dryrun cannot be combined with --apply-dag")
		}
	}

	return nil
}

func (d *DeployCmd) checkProject() error {
	depcheck := depcheck.NewDepCheck()

	var ports []configs.Port
	for _, nameVersion := range d.Celer.Project().GetPorts() {
		var port configs.Port
		if err := port.Init(d.Celer, nameVersion); err != nil {
			return err
		}

		// Check if every port have circular dependency.
		if err := depcheck.CheckCircular(d.Celer, port); err != nil {
			return err
		}

		ports = append(ports, port)
	}

	// Check if ports have conflict versions.
	if err := depcheck.CheckConflict(d.Celer, ports...); err != nil {
		return err
	}

	return nil
}

func (d *DeployCmd) resolveAllRefs() error {
	// Collect all ports (top-level + transitive dependencies) into [name@version]refs.PortInfo.
	collected := make(map[string]refs.PortInfo)

	// Match Port.visitedKey: target and host/dev contexts are distinct ports.
	collectKey := func(nameVersion string, devDep, hostDep bool) string {
		if devDep || hostDep {
			return nameVersion + "[dev]"
		}
		return nameVersion
	}

	var collect func(nameVersion string, devDep, hostDep bool) error
	collect = func(nameVersion string, devDep, hostDep bool) error {
		key := collectKey(nameVersion, devDep, hostDep)
		if _, exists := collected[key]; exists {
			return nil
		}

		port := configs.Port{DevDep: devDep, HostDep: hostDep}
		if err := port.Init(d.Celer, nameVersion); err != nil {
			return err
		}

		var (
			repoDir      string
			isThirdParty bool
		)
		if port.MatchedConfig != nil {
			repoDir = port.MatchedConfig.PortConfig.RepoDir
			isThirdParty = port.MatchedConfig.PortConfig.IsThirdParty()
		}
		collected[key] = refs.PortInfo{
			NameVersion:  port.NameVersion(),
			Url:          port.Package.Url,
			Ref:          port.Package.Ref,
			Checksum:     port.Package.Checksum,
			RepoDir:      repoDir,
			IsThirdParty: isThirdParty,
		}

		// Third-party ports never query the remote commit hash for a ref:
		// Materialize their source first (repo cache, then clone/download on a cache miss) so the
		// configured ref can be resolved to a commit locally up front, together with all other ports' commits.
		if isThirdParty && port.Package.Checksum == "" && strings.HasSuffix(port.Package.Url, ".git") {
			if _, err := port.ResolveSource(); err != nil {
				return fmt.Errorf("failed to prepare source for resolving %s -> %w", nameVersion, err)
			}
		}

		// Propagate dev/host context the same way Port.Clone does.
		for _, dep := range port.MatchedConfig.DevDependencies {
			if err := collect(dep, true, false); err != nil {
				return err
			}
		}
		for _, dep := range port.MatchedConfig.Dependencies {
			if err := collect(dep, port.DevDep, port.DevDep || port.HostDep); err != nil {
				return err
			}
		}
		return nil
	}

	for _, port := range d.Celer.Project().GetPorts() {
		if err := collect(port, false, false); err != nil {
			return err
		}
	}

	var portInfos []refs.PortInfo
	for _, info := range collected {
		portInfos = append(portInfos, info)
	}

	projectName := d.Celer.Project().GetName()
	resolvedRefs := refs.ToResolvedRefs(portInfos)

	// Store resolved commits for use during clone/checkout.
	commits := make(map[string]string, len(resolvedRefs))
	for _, ref := range resolvedRefs {
		if ref.ResolvedCommit != "" {
			commits[ref.NameVersion] = ref.ResolvedCommit
		}
	}
	refs.StoreResolvedCommits(commits)

	// Print all resolved ports ref/commit in table format.
	refs.PrintResolvedRefs(projectName, resolvedRefs)

	// Save to file in deployments.
	timestamp := time.Now().Format(fmt.Sprintf("%s_20060102_150405", projectName))
	filePath := filepath.Join(dirs.InstalledDir, "infos", "deployments", timestamp+".md")
	if err := os.MkdirAll(filepath.Dir(filePath), os.ModePerm); err != nil {
		return err
	}

	buildEnv := snapshot.BuildEnv{
		ExportedAt:   time.Now(),
		CelerVersion: d.Celer.Version(),
		Platform:     d.Celer.Platform().GetName(),
		Project:      projectName,
	}
	if err := snapshot.SaveSnapshotMarkdown(filePath, buildEnv, resolvedRefs); err != nil {
		return fmt.Errorf("failed to save snapshot -> %w", err)
	}
	logger.Printf(logger.Success, "Snapshot saved to: %s\n", filePath)

	// Abort deploy if any ref resolution failed.
	var failedPorts []string
	for _, r := range resolvedRefs {
		if r.Error != nil {
			failedPorts = append(failedPorts, r.NameVersion)
		}
	}
	if len(failedPorts) > 0 {
		return fmt.Errorf("ref resolution failed for: %s", strings.Join(failedPorts, ", "))
	}

	return nil
}

func (d *DeployCmd) Completion(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	var suggestions []string
	for _, flag := range []string{"--snapshot", "--force", "-f", "--strip", "--export-dag", "--apply-dag", "--dryrun"} {
		if strings.HasPrefix(flag, toComplete) {
			suggestions = append(suggestions, flag)
		}
	}
	return suggestions, cobra.ShellCompDirectiveNoFileComp
}
