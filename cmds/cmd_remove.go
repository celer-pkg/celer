package cmds

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/celer-pkg/celer/buildtools"
	"github.com/celer-pkg/celer/configs"
	"github.com/celer-pkg/celer/context"
	"github.com/celer-pkg/celer/depcheck"
	"github.com/celer-pkg/celer/internal/dirs"
	"github.com/celer-pkg/celer/internal/errors"
	"github.com/celer-pkg/celer/internal/fileio"
	"github.com/celer-pkg/celer/internal/logger"

	"github.com/spf13/cobra"
)

type RemoveCmd struct {
	Celer      *configs.Celer
	Dev        bool
	purge      bool
	Recursive  bool
	buildCache bool
	autoRemove bool
}

func (r *RemoveCmd) Command(celer *configs.Celer) *cobra.Command {
	r.Celer = celer
	command := &cobra.Command{
		Use:   "remove",
		Short: "Remove installed packages, optionally with their dependencies, build cache, and package files.",
		Long: `Remove installed packages, optionally with their dependencies, build cache, and package files.

This command will uninstall the specified packages from your workspace. You can control
the removal behavior using various flags.

Examples:
  celer remove boost@1.87.0          # Remove boost package
  celer remove boost@1.87.0 -r       # Remove boost and its dependencies
  celer remove boost@1.87.0 -p       # Remove boost and purge package files
  celer remove boost@1.87.0 -c       # Remove boost and clear build cache
  celer remove boost@1.87.0 -d       # Remove boost from dev dependencies
  celer remove boost@1.87.0 -rpc     # Remove with all cleanup options
  celer remove --autoremove          # Remove packages not needed by current project
  celer remove --autoremove -p -c    # Remove unused packages, archives, and build cache`,
		Args: func(cmd *cobra.Command, args []string) error {
			autoRemove, err := cmd.Flags().GetBool("autoremove")
			if err != nil {
				return err
			}
			if autoRemove {
				if len(args) > 0 {
					return fmt.Errorf("remove --autoremove does not accept package arguments")
				}
				return nil
			}
			return cobra.MinimumNArgs(1)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return r.Execute(args)
		},
		ValidArgsFunction: r.Completion,
	}

	// Register flags.
	command.Flags().BoolVarP(&r.buildCache, "build-cache", "c", false, "remove build cache along with the package")
	command.Flags().BoolVarP(&r.Recursive, "recursive", "r", false, "remove package dependencies recursively")
	command.Flags().BoolVarP(&r.purge, "purge", "p", false, "purge package files completely")
	command.Flags().BoolVarP(&r.Dev, "dev", "d", false, "remove from development dependencies")
	command.Flags().BoolVarP(&r.autoRemove, "autoremove", "a", false, "remove installed packages not needed by current project")

	// Silence cobra's error and usage output to avoid duplicate messages.
	command.SilenceErrors = true
	command.SilenceUsage = true
	return command
}

// Execute performs the main logic for package removal.
func (r *RemoveCmd) Execute(args []string) error {
	if err := buildtools.CheckTools(r.Celer, "git"); err != nil {
		return logger.PrintError(err, "failed to check build tool: git")
	}

	if r.autoRemove {
		if err := r.doAutoRemove(args); err != nil {
			return err
		}

		logger.PrintSuccess("Successfully autoremoved for %s", r.Celer.Project().GetName())
	} else {
		removed, err := r.doRemove(args)
		if err != nil {
			return err
		}

		logger.PrintSuccess("Successfully removed %s", strings.Join(removed, ", "))
	}

	return nil
}

func (r *RemoveCmd) doRemove(args []string) (removed []string, err error) {
	// Validate and normalize input arguments first.
	nameVersions, err := r.ValidatePorts(args)
	if err != nil {
		return nil, fmt.Errorf("invalid package names -> %w", err)
	}

	// Initialize celer
	if err := r.Celer.Init(); err != nil {
		return nil, fmt.Errorf("failed to initialize celer -> %w", err)
	}

	// Remove packages.
	removeOptions := configs.RemoveOptions{
		Purge:      r.purge,
		Recursive:  r.Recursive,
		BuildCache: r.buildCache,
	}

	for _, nameVersion := range nameVersions {
		var port configs.Port
		port.DevDep = r.Dev

		if err := port.Init(r.Celer, nameVersion); err != nil {
			return nil, fmt.Errorf("failed to initialize package %s -> %w", nameVersion, err)
		}

		if err := port.Remove(removeOptions); err != nil {
			return nil, fmt.Errorf("failed to remove package %s -> %w", nameVersion, err)
		}
	}

	return nameVersions, nil
}

func (r *RemoveCmd) ValidatePorts(nameVersions []string) ([]string, error) {
	regex := regexp.MustCompile(`^[a-zA-Z0-9_-]+@[a-zA-Z0-9._-]+$`)
	normalized := make([]string, 0, len(nameVersions))

	for _, nameVersion := range nameVersions {
		// In Windows PowerShell completion context, "`" can be added before "@",
		// keep behavior aligned with install/update commands.
		nameVersion = strings.ReplaceAll(nameVersion, "`", "")
		nameVersion = strings.TrimSpace(nameVersion)

		if nameVersion == "" {
			return nil, fmt.Errorf("empty package name")
		}

		if !regex.MatchString(nameVersion) {
			return nil, fmt.Errorf("invalid package name format: %s (expected format: name@version)", nameVersion)
		}

		normalized = append(normalized, nameVersion)
	}

	return normalized, nil
}

func (r *RemoveCmd) doAutoRemove(args []string) error {
	var (
		err         error
		packages    []string
		devPackages []string
	)

	if len(args) > 0 {
		return fmt.Errorf("remove --autoremove does not accept package arguments")
	}
	if r.Recursive || r.Dev {
		return fmt.Errorf("--recursive and --dev cannot be used with --autoremove")
	}

	// Initialize celer
	if err := r.Celer.Init(); err != nil {
		return fmt.Errorf("failed to initialize celer -> %w", err)
	}

	// Collect packages/devPackages that belongs to project.
	for _, nameVersion := range r.Celer.Project().GetPorts() {
		packages, err = projectPackages(r.Celer, nameVersion, packages)
		if err != nil {
			return fmt.Errorf("failed to collect packages -> %w", err)
		}
		devPackages, err = projectDevPackages(r.Celer, nameVersion, devPackages)
		if err != nil {
			return fmt.Errorf("failed to collect dev packages -> %w", err)
		}
	}

	ports, devPorts, err := portsForAutoremove(r.Celer)
	if err != nil {
		return fmt.Errorf("failed to query installed packages -> %w", err)
	}

	for _, port := range ports {
		if slices.Contains(packages, port) {
			continue
		}
		if err := r.removeInstalled(port, false); err != nil {
			if errors.Is(err, errors.ErrPortNotFound) {
				os.RemoveAll(filepath.Join(dirs.BuildtreesDir, port))
			} else {
				return fmt.Errorf("failed to autoremove %s -> %w", port, err)
			}
		}
	}

	for _, devPort := range devPorts {
		if slices.Contains(devPackages, devPort) {
			continue
		}
		if err := r.removeInstalled(devPort, true); err != nil {
			if errors.Is(err, errors.ErrPortNotFound) {
				os.RemoveAll(filepath.Join(dirs.BuildtreesDir, devPort))
			} else {
				return fmt.Errorf("failed to autoremove %s -> %w", devPort, err)
			}
		}
	}

	return nil
}

func (r *RemoveCmd) removeInstalled(nameVersion string, dev bool) error {
	var port configs.Port
	port.DevDep = dev
	port.HostDep = dev
	if err := port.Init(r.Celer, nameVersion); err != nil {
		return err
	}

	options := configs.RemoveOptions{
		Purge:      r.purge,
		Recursive:  false,
		BuildCache: r.buildCache,
	}
	return port.Remove(options)
}

func (r *RemoveCmd) Completion(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	var suggestions []string

	// Add installed package suggestions unless --autoremove is already selected.
	autoRemove, _ := cmd.Flags().GetBool("autoremove")
	if !autoRemove {
		suggestions = append(suggestions, r.GetSuggestions(toComplete)...)
	}

	// Add flag suggestions.
	flags := []string{
		"--build-cache", "-c",
		"--recursive", "-r",
		"--purge", "-p",
		"--dev", "-d",
		"--autoremove", "-a",
	}

	for _, flag := range flags {
		if strings.HasPrefix(flag, toComplete) {
			suggestions = append(suggestions, flag)
		}
	}

	// Keep completion list stable and deduplicated.
	seen := make(map[string]bool, len(suggestions))
	unique := make([]string, 0, len(suggestions))
	for _, suggestion := range suggestions {
		if seen[suggestion] {
			continue
		}
		seen[suggestion] = true
		unique = append(unique, suggestion)
	}

	return unique, cobra.ShellCompDirectiveNoFileComp
}

// getSuggestions returns list of installed packages matching the completion prefix.
func (r *RemoveCmd) GetSuggestions(toComplete string) []string {
	// Initialize celer to get current platform/project/buildType configuration.
	if err := r.Celer.Init(); err != nil {
		return []string{} // Ignore error.
	}

	// Build the trace directory path for current platform/project/buildType configuration.
	libraryDir := filepath.Join(
		r.Celer.Platform().GetName(),
		r.Celer.Project().GetName(),
		r.Celer.BuildType(),
	)

	traceDir := filepath.Join(dirs.InstalledDir, "infos", "traces", libraryDir)
	if !fileio.PathExists(traceDir) {
		return []string{} // Ignore error.
	}

	var packages []string
	entries, err := os.ReadDir(traceDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{} // Ignore error.
		}
		return packages
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if cutted, ok := strings.CutSuffix(entry.Name(), ".trace"); ok {
			if strings.HasPrefix(cutted, toComplete) {
				packages = append(packages, cutted)
			}
		}
	}

	return packages
}

func portsForAutoremove(ctx context.Context) (ports []string, devPorts []string, err error) {
	// Merge installed ports and cached ports.
	installedPorts, err := listInstalledPorts(ctx.LibraryFolder())
	if err != nil {
		return nil, nil, err
	}
	cachedPorts, err := listCachedPorts(ctx.LibraryFolder())
	if err != nil {
		return nil, nil, err
	}
	ports = mergePackages(installedPorts, cachedPorts)

	// Merge installed dev ports and cached dev ports.
	devLibraryDir := ctx.Platform().GetHostName() + "-dev"
	installedDevPorts, err := listInstalledPorts(devLibraryDir)
	if err != nil {
		return nil, nil, err
	}
	cachedDevPorts, err := listCachedPorts(devLibraryDir)
	if err != nil {
		return nil, nil, err
	}
	devPorts = mergePackages(installedDevPorts, cachedDevPorts)
	return
}

func listCachedPorts(libraryDir string) ([]string, error) {
	packageDir := filepath.Join(dirs.PackagesDir, libraryDir)
	entries, err := os.ReadDir(packageDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var packages []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		packages = append(packages, entry.Name())
	}

	return packages, nil
}

func mergePackages(base []string, extras []string) []string {
	for _, item := range extras {
		if !slices.Contains(base, item) {
			base = append(base, item)
		}
	}
	return base
}

func projectPackages(ctx context.Context, nameVersion string, packages []string) ([]string, error) {
	var port configs.Port
	if err := port.Init(ctx, nameVersion); err != nil {
		return nil, err
	}

	depcheck := depcheck.NewDepCheck()
	if err := depcheck.CheckCircular(ctx, port); err != nil {
		return nil, fmt.Errorf("found circular dependence %s -> %w", nameVersion, err)
	}
	if err := depcheck.CheckConflict(ctx, port); err != nil {
		return nil, fmt.Errorf("found version conflict %s -> %w", nameVersion, err)
	}

	if !slices.Contains(packages, nameVersion) {
		packages = append(packages, nameVersion)
	}

	for _, devPackage := range port.MatchedConfig.Dependencies {
		if !slices.Contains(packages, devPackage) {
			packages = append(packages, devPackage)

			var err error
			packages, err = projectPackages(ctx, devPackage, packages)
			if err != nil {
				return nil, fmt.Errorf("failed to collect package for %s -> %w", devPackage, err)
			}
		}
	}

	return packages, nil
}

func projectDevPackages(ctx context.Context, nameVersion string, devPackages []string) ([]string, error) {
	var port configs.Port
	if err := port.Init(ctx, nameVersion); err != nil {
		return nil, err
	}

	depcheck := depcheck.NewDepCheck()
	if err := depcheck.CheckCircular(ctx, port); err != nil {
		return nil, fmt.Errorf("found circular dependence when collecting dev package %s -> %w", nameVersion, err)
	}
	if err := depcheck.CheckConflict(ctx, port); err != nil {
		return nil, fmt.Errorf("found version conflict when collecting dev package %s -> %w", nameVersion, err)
	}

	for _, depNameVersion := range port.MatchedConfig.DevDependencies {
		if !slices.Contains(devPackages, depNameVersion) {
			devPackages = append(devPackages, depNameVersion)
			var err error
			devPackages, err = projectDevPackages(ctx, depNameVersion, devPackages)
			if err != nil {
				return nil, err
			}
		}
	}

	// Dev dependencies' regular dependencies are installed under host-dev too.
	for _, depNameVersion := range port.MatchedConfig.Dependencies {
		if !slices.Contains(devPackages, depNameVersion) {
			devPackages = append(devPackages, depNameVersion)
			var err error
			devPackages, err = projectDevPackages(ctx, depNameVersion, devPackages)
			if err != nil {
				return nil, err
			}
		}
	}

	return devPackages, nil
}

func listInstalledPorts(libraryDir string) ([]string, error) {
	traceDir := filepath.Join(dirs.InstalledDir, "infos", "traces", libraryDir)
	entries, err := os.ReadDir(traceDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var packages []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if cutted, ok := strings.CutSuffix(entry.Name(), ".trace"); ok {
			packages = append(packages, cutted)
		}
	}

	return packages, nil
}
