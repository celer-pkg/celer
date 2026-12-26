package cmds

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/celer-pkg/celer/buildtools"
	"github.com/celer-pkg/celer/configs"
	"github.com/celer-pkg/celer/internal/dirs"
	"github.com/celer-pkg/celer/internal/fileio"
	"github.com/celer-pkg/celer/internal/git"
	"github.com/celer-pkg/celer/internal/logger"

	"github.com/spf13/cobra"
)

type UpdateCmd struct {
	Celer     *configs.Celer
	ConfRepo  bool
	PortsRepo bool
	Recursive bool
	Force     bool
}

func (u *UpdateCmd) Command(celer *configs.Celer) *cobra.Command {
	u.Celer = celer
	command := &cobra.Command{
		Use:   "update",
		Short: "Update conf repo, ports config repo or project repo.",
		Long: `Update conf repo, ports config repo or project repo.

This command supports three types of updates:
  1. Update conf repository (configuration files)
  2. Update ports repository (port configuration files)
  3. Update source code repositories of third-party libraries

Examples:
  celer update --conf-repo                      # Update conf repository
  celer update --ports-repo                     # Update ports repository
  celer update zlib@1.3.1                       # Update single port
  celer update entt@3.16.0 fakeit@2.5.0         # Update multiple ports
  celer update --recursive ffmpeg@3.4.13        # Update port and all its dependencies
  celer update --force boost@1.82.0             # Force update (overwrites local changes)`,
		Args: u.validateArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return u.doUpdate(args)
		},
		ValidArgsFunction: u.Completion,
	}

	// Register flags.
	command.Flags().BoolVarP(&u.ConfRepo, "conf-repo", "c", false, "update conf repo")
	command.Flags().BoolVarP(&u.PortsRepo, "ports-repo", "p", false, "update ports repo")
	command.Flags().BoolVarP(&u.Force, "force", "f", false, "update forcibly")
	command.Flags().BoolVarP(&u.Recursive, "recursive", "r", false, "update recursively")

	command.MarkFlagsMutuallyExclusive("conf-repo", "ports-repo")

	// Silence cobra's error and usage output to avoid duplicate messages.
	command.SilenceErrors = true
	command.SilenceUsage = true
	return command
}

func (u *UpdateCmd) validateArgs(cmd *cobra.Command, args []string) error {
	confRepo, err := cmd.Flags().GetBool("conf-repo")
	if err != nil {
		return err
	}

	portsRepo, err := cmd.Flags().GetBool("ports-repo")
	if err != nil {
		return err
	}

	recursive, err := cmd.Flags().GetBool("recursive")
	if err != nil {
		return err
	}

	if confRepo || portsRepo {
		if len(args) > 0 {
			return fmt.Errorf("positional arguments are not allowed with --conf-repo or --ports-repo")
		}
		if recursive {
			return fmt.Errorf("--recursive is only valid when updating specific ports")
		}
		return nil
	}

	if len(args) == 0 {
		return fmt.Errorf("requires at least one port argument when neither --conf-repo nor --ports-repo is set")
	}

	return nil
}

func (u *UpdateCmd) doUpdate(args []string) error {
	// Initialize celer configuration.
	if err := u.Celer.Init(); err != nil {
		return logger.PrintError(err, "failed to initialize celer.")
	}

	// Make sure git is available.
	if err := buildtools.CheckTools(u.Celer, "git"); err != nil {
		return logger.PrintError(err, "failed to check if git is available")
	}

	// Repo update can not be done in offline mode.
	if u.Celer.Offline() {
		return logger.PrintError(
			fmt.Errorf("celer update requires network access to fetch remote refs - disable offline mode (celer configure --offline=false) to update"),
			"failed to execute update command",
		)
	}

	// Perform update based on flags.
	if u.ConfRepo {
		if err := u.UpdateConfRepo(); err != nil {
			return logger.PrintError(err, "failed to update conf repository.")
		}
		logger.PrintSuccess("successfully updated conf repository.")
	} else if u.PortsRepo {
		if err := u.UpdatePortsRepo(); err != nil {
			return logger.PrintError(err, "failed to update ports repository.")
		}
		logger.PrintSuccess("successfully updated ports repository.")
	} else {
		if err := u.UpdateProjectRepos(args); err != nil {
			return logger.PrintError(err, "failed to update port repository.")
		}
		if len(args) == 1 {
			logger.PrintSuccess("successfully updated %s", args[0])
		} else {
			logger.PrintSuccess("successfully updated %d ports", len(args))
		}
	}

	return nil
}

func (u *UpdateCmd) UpdateConfRepo() error {
	repoDir := filepath.Join(dirs.WorkspaceDir, "conf")

	// Fallback to the clone's origin when conf_url is missing, and write it back so
	// the setting is not lost again on the next command.
	url := u.Celer.ConfRepoUrl()
	if url == "" {
		return fmt.Errorf("conf repo url is missing -> set it with 'celer init --url=<conf repo>'")
	}
	if url != strings.TrimSpace(u.Celer.Main.ConfUrl) {
		if err := u.Celer.SetConfUrl(url); err != nil {
			return err
		}
	}

	return git.UpdateRepo("conf repo", repoDir, url, "", u.Force)
}

func (u *UpdateCmd) UpdatePortsRepo() error {
	repoDir := filepath.Join(dirs.WorkspaceDir, "ports")
	portsRepoUrl := u.Celer.PortsRepoUrl()

	// A ports_baseline is either a pinned commit or a branch to follow, and a configured
	// project always has one - project.Init() rejects an empty value. Without one the
	// workspace runs on the built-in default project, which pins nothing.
	baseline := strings.TrimSpace(u.Celer.Project().GetPortsBaseline())
	if baseline == "" {
		return git.UpdateRepo("ports repo", repoDir, portsRepoUrl, "", u.Force)
	}

	// Uncommitted work should be warned.
	if fileio.PathExists(filepath.Join(repoDir, ".git")) {
		modified, err := git.IsModified(repoDir)
		if err != nil {
			return err
		}
		if modified && u.Force {
			logger.PrintWarning("--force discards the uncommitted changes in the ports repo.")
		}
	}

	// A commit hash is reset back to, a branch is checked out and pulled to its latest;
	// UpdateRepo picks the right one from the baseline itself.
	if err := git.UpdateRepo("ports repo", repoDir, portsRepoUrl, baseline, u.Force); err != nil {
		return fmt.Errorf("failed to update ports repo to ports_baseline '%s' -> %w", baseline, err)
	}

	if commit, err := git.GetCommitHash(repoDir); err == nil {
		logger.PrintHint("ports repo is at '%s' (ports_baseline '%s')", commit, baseline)
	}

	return nil
}

func (u *UpdateCmd) UpdateProjectRepos(nameVersions []string) error {
	if len(nameVersions) == 0 {
		return fmt.Errorf("no ports specified to update")
	}

	// Use visited map to prevent infinite recursion in case of circular dependencies.
	visited := make(map[string]bool)

	for _, nameVersion := range nameVersions {
		nameVersion = strings.ReplaceAll(nameVersion, "`", "")
		if err := u.UpdatePortRepo(nameVersion, visited); err != nil {
			return err
		}
	}

	return nil
}

func (u *UpdateCmd) UpdatePortRepo(nameVersion string, visited map[string]bool) error {
	// Check for circular dependencies.
	if visited[nameVersion] {
		return nil // Already processed, skip.
	}
	visited[nameVersion] = true

	// Read port file.
	var port configs.Port
	if err := port.Init(u.Celer, nameVersion); err != nil {
		return fmt.Errorf("failed to init %s -> %w", nameVersion, err)
	}

	// Update repos of port's dependencies.
	if u.Recursive {
		for _, nameVersion := range port.MatchedConfig.Dependencies {
			if err := u.UpdatePortRepo(nameVersion, visited); err != nil {
				return err
			}
		}
	}

	// No need to update port if it's not git repo or its code doesn't exist.
	srcDir := filepath.Join(dirs.WorkspaceDir, "buildtrees", nameVersion, "src")
	if !fileio.PathExists(srcDir) {
		logger.PrintWarning("Src dir not found for %s, updating source is skipped.", nameVersion)
		return nil
	}

	// Do not update local git repo for archive repo.
	if !strings.HasSuffix(port.Package.Url, ".git") {
		logger.PrintWarning("%s is not a remote git repo, updating source is skipped.", nameVersion)
		return nil
	}

	// Update port.
	if err := git.UpdateRepo(nameVersion, srcDir, port.Package.Url, port.Package.Ref, u.Force); err != nil {
		return err
	}

	return nil
}

func (u *UpdateCmd) Completion(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	var suggestions []string
	var buildtreesDir = dirs.BuildtreesDir

	// Support port completion.
	if fileio.PathExists(buildtreesDir) {
		entities, err := os.ReadDir(buildtreesDir)
		if err != nil {
			return suggestions, cobra.ShellCompDirectiveNoFileComp
		}

		for _, entity := range entities {
			// Skip hash-named build folders created by short_build_folder.
			if entity.IsDir() && strings.Contains(entity.Name(), "@") && strings.HasPrefix(entity.Name(), toComplete) {
				suggestions = append(suggestions, entity.Name())
			}
		}
	}

	// Support project completion.
	suggestions = append(suggestions, projectNamesCompletion(toComplete)...)

	// Support flags completion.
	flags := []string{
		"--conf-repo", "-c",
		"--ports-repo", "-p",
		"--recursive", "-r",
		"--force", "-f",
	}
	for _, flag := range flags {
		if strings.HasPrefix(flag, toComplete) {
			suggestions = append(suggestions, flag)
		}
	}

	return suggestions, cobra.ShellCompDirectiveNoFileComp
}
