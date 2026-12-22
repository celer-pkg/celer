package configs

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/celer-pkg/celer/context"
	"github.com/celer-pkg/celer/internal/dirs"
	"github.com/celer-pkg/celer/internal/errors"
	"github.com/celer-pkg/celer/internal/fileio"
	"github.com/celer-pkg/celer/internal/logger"

	"github.com/BurntSushi/toml"
)

// DefaultProjectName is the built-in project used when celer.toml does not name one, so
// a fresh workspace can build something right away. It lists no ports and pins nothing.
const DefaultProjectName = "default"

// ================================ Python ================================ //

type Python struct {
	Version        string   `toml:"version,omitempty"`          // Python version to install, e.g. "3.11.5".
	IndexUrl       string   `toml:"index_url,omitempty"`        // Primary PyPI index URL.
	ExtraIndexUrls []string `toml:"extra_index_urls,omitempty"` // Extra PyPI indexes to search for packages.
	TrustedHosts   []string `toml:"trusted_hosts,omitempty"`    // Hosts allowed to serve packages without TLS verification.
	CondaChannels  []string `toml:"conda_channels,omitempty"`   // Conda channels used to resolve Python packages.
}

func (p *Python) GetVersion() string          { return p.Version }
func (p *Python) GetIndexUrl() string         { return p.IndexUrl }
func (p *Python) GetExtraIndexUrls() []string { return p.ExtraIndexUrls }
func (p *Python) GetTrustedHosts() []string   { return p.TrustedHosts }
func (p *Python) GetCondaChannels() []string  { return p.CondaChannels }

// ================================ Project ================================ //

type Project struct {
	TargetPlatform string   `toml:"target_platform,omitempty"` // Target platform this project builds for.
	PortsBaseline  string   `toml:"ports_baseline"`            // Required ports repo revision: can be commit hash or a branch name.
	BuildType      string   `toml:"build_type"`                // Build type for this project, e.g. Release/Debug/RelWithDebInfo/MinSizeRel.
	Ports          []string `toml:"ports"`                     // Runtime ports this project depends on, in name@version form.
	Vars           []string `toml:"vars"`                      // CMake variables passed to every port build, in KEY=VALUE form.
	Envs           []string `toml:"envs"`                      // Environment variables exported to every port build, in KEY=VALUE form.
	Macros         []string `toml:"macros"`                    // C/C++ macro definitions, in NAME=VALUE or NAME form.
	Python         *Python  `toml:"python,omitempty"`          // Optional project-level Python/conda configuration.

	// Internal fields.
	Name string          `toml:"-"` // project name, derived from its directory; not serialized
	ctx  context.Context // execution context used when deploying the project's ports
}

// CleanProjectName normalizes a project name and rejects names that are not a
// single path element so they cannot escape conf/projects.
func CleanProjectName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("project name is empty")
	}
	if name == "." || name == ".." || strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
		return "", fmt.Errorf("invalid project name %q", name)
	}
	return name, nil
}

func (p *Project) Init(ctx context.Context, projectName string) error {
	projectName, err := CleanProjectName(projectName)
	if err != nil {
		return err
	}

	// Check if project file exists.
	projectPath := dirs.GetProjectPath(projectName)
	if !fileio.PathExists(projectPath) {
		return fmt.Errorf("%w: %s", errors.ErrProjectNotExist, projectName)
	}

	// Read the project file.
	bytes, err := os.ReadFile(projectPath)
	if err != nil {
		return err
	}

	// Decode into a fresh Project so fields omitted by this file don't retain
	// values from a previously loaded project.
	project := Project{ctx: ctx}
	if err := toml.Unmarshal(bytes, &project); err != nil {
		return fmt.Errorf("failed to read %s -> %w", projectPath, err)
	}

	// Normalize the default platform name.
	project.TargetPlatform = strings.TrimSpace(project.TargetPlatform)

	// ports_baseline is mandatory.
	project.PortsBaseline = strings.TrimSpace(project.PortsBaseline)
	if project.PortsBaseline == "" {
		return fmt.Errorf("no 'ports_baseline' is defined in %s, it's used to pin the ports repo with a commit hash or a branch", projectPath)
	}

	// Default build_type.
	if project.BuildType == "" {
		project.BuildType = "Release"
	}

	// Set values of internal fields.
	project.Name = projectName
	*p = project
	return nil
}

func (p Project) Write(projectPath string, override bool) error {
	// Mandatory: there must never be a project without a pinned ports repo.
	p.PortsBaseline = strings.TrimSpace(p.PortsBaseline)
	if p.PortsBaseline == "" {
		return fmt.Errorf("ports_baseline is required: it pins the ports repo of the project with a commit hash, or names a branch to follow")
	}

	if p.BuildType == "" {
		p.BuildType = "Release"
	}
	if len(p.Ports) == 0 {
		p.Ports = []string{}
	}
	if len(p.Vars) == 0 {
		p.Vars = []string{}
	}
	if len(p.Envs) == 0 {
		p.Envs = []string{}
	}
	if len(p.Macros) == 0 {
		p.Macros = []string{}
	}

	bytes, err := toml.Marshal(p)
	if err != nil {
		return err
	}

	// Check if the project file already exists.
	if fileio.PathExists(projectPath) && !override {
		return fmt.Errorf("the project %q is already exists", logger.WorkspaceRelPath(projectPath))
	}

	// Make sure the parent directory exists.
	if err := os.MkdirAll(filepath.Dir(projectPath), os.ModePerm); err != nil {
		return err
	}

	return os.WriteFile(projectPath, bytes, os.ModePerm)
}

func (p Project) GetName() string           { return p.Name }
func (p Project) GetPortsBaseline() string  { return p.PortsBaseline }
func (p Project) GetTargetPlatform() string { return p.TargetPlatform }
func (p Project) GetPorts() []string        { return p.Ports }
func (p Project) GetVars() []string         { return p.Vars }
func (p Project) GetEnvs() []string         { return p.Envs }

func (p Project) GetPythonConfig() context.PythonConfig {
	if p.Python != nil {
		return p.Python
	}
	return nil
}

func (p Project) deploy(force, dryRun bool) error {
	options := InstallOptions{
		Force:           force,
		Recursive:       true,
		SourcesPrepared: true,
	}

	// Fresh bookkeeping for this deploy run.
	visitedPorts = map[string]bool{}
	clonedPorts = map[string]bool{}
	deployedPorts = map[string]bool{}

	// Collect a single deploy-wide report that includes all project ports.
	deployReport := newInstallReport(p.GetName())

	// Step1: prepare everything a build needs, same as dry-run:
	//  - Fetch/restore all sources and check build tools.
	//  - Warm the meta cache before any compilation starts.
	ports := make([]*Port, 0, len(p.Ports))
	for _, nameVersion := range p.Ports {
		port := &Port{}
		if err := port.Init(p.ctx, nameVersion); err != nil {
			return fmt.Errorf("failed to init %s -> %w", nameVersion, err)
		}
		ports = append(ports, port)
	}
	if err := preparePorts(ports); err != nil {
		return err
	}

	// Step2: setup build platform.
	if err := p.ctx.Platform().Setup(); err != nil {
		return fmt.Errorf("failed to set up platform -> %w", err)
	}

	// Step3: install/compile all ports when it's not a dryrun.
	if !dryRun {
		for _, port := range ports {
			port.installReport = deployReport
			if _, err := port.Install(options); err != nil {
				return fmt.Errorf("failed to install %s -> %w", port.NameVersion(), err)
			}
		}
	}

	return nil
}
