package buildsystems

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/celer-pkg/celer/buildtools"
	"github.com/celer-pkg/celer/internal/expr"
	"github.com/celer-pkg/celer/internal/fileio"
)

func NewPip(config *BuildConfig) *pip {
	return &pip{BuildConfig: config}
}

// pip installs python_packages. Target ports use the target Python (under qemu
// through a private binfmt_misc namespace when cross-compiling); dev/host ports
// use the host venv.
type pip struct {
	*BuildConfig
}

func (p pip) Name() string {
	return "pip"
}

func (p pip) configured() bool {
	return false
}

func (p pip) CheckTools() []string {
	toolchain := p.Ctx.Platform().GetToolchain()
	tools := p.defaultBuildTools()
	candidates := []struct{ processor, systemName string }{
		{p.BuildConfig.SystemProcessor, p.BuildConfig.SystemName},
		{toolchain.GetSystemProcessor(), toolchain.GetSystemName()},
	}
	for _, candidate := range candidates {
		processor := expr.FormatProcessor(candidate.processor)
		if !strings.EqualFold(candidate.systemName, "linux") {
			continue
		}
		if processor == "" || processor == expr.FormatProcessor(runtime.GOARCH) {
			continue
		}
		tool := "qemu-" + processor
		if _, ok := binfmtTargets[processor]; !ok || slices.Contains(tools, tool) {
			continue
		}
		tools = append(tools, tool)
	}
	return tools
}

func (p pip) Configure(options []string) error {
	toolchain := p.Ctx.Platform().GetToolchain()
	rootfs := p.Ctx.Platform().GetRootFS()

	// Host-side dev dependencies must not inherit the target toolchain's
	// CC/CXX/AR... from previously built cross package.
	if (p.DevDep || p.HostDev) && toolchain.GetName() != "msvc" && toolchain.GetName() != "clang-cl" {
		toolchain.ClearEnvs()
	} else {
		toolchain.SetEnvs(rootfs, p.Name(), p.Envs)
	}

	return nil
}

func (p pip) Build(options []string) error {
	if len(p.PythonPackages) == 0 {
		return fmt.Errorf("build_system 'pip' requires python_packages for %s", p.PortConfig.nameVersion())
	}

	if err := os.MkdirAll(p.PortConfig.BuildDir, os.ModePerm); err != nil {
		return fmt.Errorf("failed to create build dir %s -> %w", p.PortConfig.BuildDir, err)
	}

	targetDir, err := p.targetSitePackages()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(targetDir, os.ModePerm); err != nil {
		return fmt.Errorf("failed to create python target dir %s -> %w", targetDir, err)
	}

	requirementsFile, err := p.writeRequirements()
	if err != nil {
		return err
	}
	pythonExe, err := p.pythonExecutable()
	if err != nil {
		return err
	}
	if err := p.ensureBinfmtWrapper(); err != nil {
		return err
	}
	wheelhouse, err := p.wheelhouseDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(wheelhouse, os.ModePerm); err != nil {
		return fmt.Errorf("failed to create python wheelhouse %s -> %w", wheelhouse, err)
	}

	// Prefer an existing wheelhouse. If it is incomplete, refresh it online.
	if wheelhouseHasFiles(wheelhouse) {
		if err := p.installFromWheelhouse(pythonExe, wheelhouse, targetDir, requirementsFile); err == nil {
			return nil
		} else if p.Ctx.Offline() {
			return fmt.Errorf("offline mode: failed to install %s from wheelhouse %s -> %w",
				p.PortConfig.nameVersion(), wheelhouse, err)
		}

		// The cached wheel set was incomplete. Clear the partial install before
		// refreshing the wheelhouse and retrying.
		if err := os.RemoveAll(targetDir); err != nil {
			return fmt.Errorf("failed to clean incomplete python target dir %s -> %w", targetDir, err)
		}
		if err := os.MkdirAll(targetDir, os.ModePerm); err != nil {
			return fmt.Errorf("failed to recreate python target dir %s -> %w", targetDir, err)
		}
	} else if p.Ctx.Offline() {
		return fmt.Errorf("offline mode: no python packages available in %s for %s",
			wheelhouse, p.PortConfig.nameVersion())
	}

	if err := p.downloadWheels(pythonExe, wheelhouse, requirementsFile); err != nil {
		return err
	}
	return p.installFromWheelhouse(pythonExe, wheelhouse, targetDir, requirementsFile)
}

func (p pip) Install(options []string) error {
	return nil
}

func (p pip) pythonEnvRequired() bool {
	return (p.DevDep || p.HostDev) && len(p.PythonPackages) > 0
}

func (p pip) writeRequirements() (string, error) {
	requirementsFile := filepath.Join(p.PortConfig.BuildDir, "requirements.txt")
	var requirements strings.Builder
	for _, packageSpec := range p.PythonPackages {
		normalized, err := formatPythonPackage(p.expandVariables(packageSpec))
		if err != nil {
			return "", err
		}
		requirements.WriteString(normalized)
		requirements.WriteString("\n")
	}
	if err := os.WriteFile(requirementsFile, []byte(requirements.String()), 0o644); err != nil {
		return "", fmt.Errorf("failed to write %s -> %w", requirementsFile, err)
	}
	return requirementsFile, nil
}

func (p pip) installFromWheelhouse(pythonExe, wheelhouse, targetDir, requirementsFile string) error {
	args := []string{
		"-s", "-m", "pip", "install", "--upgrade",
		"--no-index", "--find-links", wheelhouse,
		"--target", targetDir,
		"-r", requirementsFile,
	}
	return p.runPip("build", pythonExe, args)
}

func (p pip) downloadWheels(pythonExe, wheelhouse, requirementsFile string) error {
	args := []string{
		"-s", "-m", "pip", "wheel",
		"--use-pep517",
		"-w", wheelhouse,
		"-r", requirementsFile,
	}
	args = append(args, p.indexArgs()...)
	return p.runPip("download", pythonExe, args)
}

func (p pip) runPip(logSuffix, pythonPath string, args []string) error {
	command, commandArgs := pythonPath, args
	emulated := p.needsEmulation()
	if emulated {
		command = "unshare"
		commandArgs = []string{
			"--user", "--map-root-user", "--mount", "--propagation", "private",
			p.binfmtWrapperPath(), pythonPath,
		}
		commandArgs = append(commandArgs, args...)
	}

	executor := p.newExecutor(fmt.Sprintf("[pip %s %s]", p.PortConfig.nameVersion(), logSuffix), command, commandArgs...)
	executor.SetWorkDir(p.PortConfig.BuildDir)
	executor.SetLogPath(p.GetLogPath(logSuffix))
	if emulated {
		if rootfs := p.Ctx.Platform().GetRootFS(); rootfs != nil {
			executor.SetEnv("QEMU_LD_PREFIX", rootfs.GetAbsDir())
		}
	}
	return executor.Execute()
}

func (p pip) indexArgs() []string {
	var args []string
	pythonConfig := p.Ctx.Project().GetPythonConfig()
	if pythonConfig == nil {
		return nil
	}
	if indexURL := pythonConfig.GetIndexUrl(); indexURL != "" {
		args = append(args, "-i", indexURL)
	}
	for _, extraIndexURL := range pythonConfig.GetExtraIndexUrls() {
		args = append(args, "--extra-index-url", extraIndexURL)
	}
	for _, trustedHost := range pythonConfig.GetTrustedHosts() {
		args = append(args, "--trusted-host", trustedHost)
	}
	return args
}

func (p pip) pythonExecutable() (string, error) {
	if p.DevDep || p.HostDev {
		if buildtools.PythonTool == nil || buildtools.PythonTool.Path == "" {
			return "", fmt.Errorf("python tool is not available for %s", p.PortConfig.nameVersion())
		}
		return buildtools.PythonTool.Path, nil
	}

	pythonVersion, err := p.pythonVersion()
	if err != nil {
		return "", err
	}

	var candidates []string
	if strings.EqualFold(p.Ctx.Platform().GetToolchain().GetSystemName(), "windows") {
		candidates = []string{"python.exe"}
	} else if strings.HasPrefix(pythonVersion, "2") {
		candidates = []string{"python2", "python"}
	} else {
		candidates = []string{"python3", "python"}
	}

	for _, candidate := range candidates {
		pythonPath := filepath.Join(p.PortConfig.StagingDir, p.PortConfig.LibraryDir, "bin", candidate)
		if fileio.PathExists(pythonPath) {
			return pythonPath, nil
		}
	}
	return "", fmt.Errorf("target python is not available under %s/bin (tried %s), add cpython@<version> to dependencies of %s",
		filepath.Join(p.PortConfig.StagingDir, p.PortConfig.LibraryDir), strings.Join(candidates, ", "), p.PortConfig.nameVersion())
}

func (p pip) pythonVersion() (string, error) {
	if p.DevDep || p.HostDev {
		if buildtools.PythonTool != nil && buildtools.PythonTool.Version != "" {
			return buildtools.PythonTool.Version, nil
		}
		return "", fmt.Errorf("python tool is not available for %s", p.PortConfig.nameVersion())
	}

	pythonVersion := cpythonMinorVersion(p.Dependencies)
	if pythonVersion == "" {
		return "", fmt.Errorf("cannot determine target Python version for %s, add cpython@<version> to dependencies",
			p.PortConfig.nameVersion())
	}
	return pythonVersion, nil
}

func (p pip) targetSitePackages() (string, error) {
	if p.DevDep || p.HostDev {
		if buildtools.PythonTool == nil {
			return "", fmt.Errorf("python tool is not available for %s", p.PortConfig.nameVersion())
		}
		return filepath.Join(p.PortConfig.PackageDir, buildtools.PythonTool.SitePackagesDir()), nil
	}

	pythonVersion, err := p.pythonVersion()
	if err != nil {
		return "", err
	}

	if strings.EqualFold(p.Ctx.Platform().GetToolchain().GetSystemName(), "windows") {
		return filepath.Join(p.PortConfig.PackageDir, "Lib", "site-packages"), nil
	}
	return filepath.Join(p.PortConfig.PackageDir, "lib", "python"+minorVersion(pythonVersion), "site-packages"), nil
}

func (p pip) wheelhouseDir() (string, error) {
	pythonVersion, err := p.pythonVersion()
	if err != nil {
		return "", err
	}

	scope := expr.FormatProcessor(p.Ctx.Platform().GetToolchain().GetSystemProcessor()) + "-" +
		strings.ToLower(strings.TrimSpace(p.Ctx.Platform().GetToolchain().GetSystemName()))
	if p.DevDep || p.HostDev {
		scope = expr.FormatProcessor(runtime.GOARCH) + "-" + runtime.GOOS
	}
	return filepath.Join(p.Ctx.Downloads(), "python-wheels", "py"+minorVersion(pythonVersion)+"-"+scope), nil
}

// needsEmulation reports whether pip must execute target binaries through qemu.
func (p pip) needsEmulation() bool {
	if runtime.GOOS != "linux" || p.DevDep || p.HostDev {
		return false
	}
	processor := expr.FormatProcessor(p.Ctx.Platform().GetToolchain().GetSystemProcessor())
	return processor != "" && processor != expr.FormatProcessor(runtime.GOARCH)
}

func (p pip) binfmtWrapperPath() string {
	return filepath.Join(p.PortConfig.BuildDir, "binfmt-exec.sh")
}

// ensureBinfmtWrapper writes the wrapper and verifies the private namespace by
// running it with /bin/true.
func (p pip) ensureBinfmtWrapper() error {
	if !p.needsEmulation() {
		return nil
	}

	processor := expr.FormatProcessor(p.Ctx.Platform().GetToolchain().GetSystemProcessor())
	emulator, err := p.emulatorPath(processor)
	if err != nil {
		return err
	}
	script, err := binfmtWrapperScript(processor, emulator)
	if err != nil {
		return err
	}
	wrapper := p.binfmtWrapperPath()
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		return fmt.Errorf("failed to write binfmt wrapper %s -> %w", wrapper, err)
	}

	probe := exec.Command("unshare", "--user", "--map-root-user", "--mount", "--propagation", "private", wrapper, "/bin/true")
	if output, err := probe.CombinedOutput(); err != nil {
		return fmt.Errorf("cannot execute %s binaries on %s: private binfmt_misc is unavailable (%v: %s); enable unprivileged user namespaces or put a prebuilt wheel in the wheelhouse",
			processor, expr.FormatProcessor(runtime.GOARCH), err, strings.TrimSpace(string(output)))
	}
	return nil
}

// emulatorPath returns the absolute qemu path required by binfmt_misc.
func (p pip) emulatorPath(processor string) (string, error) {
	if _, ok := binfmtTargets[processor]; !ok {
		return "", fmt.Errorf("cannot emulate target processor %q for %s: no qemu binfmt registration is defined",
			processor, p.PortConfig.nameVersion())
	}
	name := "qemu-" + processor + "-static"
	path, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("failed to locate %s for %s, the qemu tool should provide it -> %w",
			name, p.PortConfig.nameVersion(), err)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("failed to resolve %s -> %w", name, err)
	}
	if err := validateBinfmtInterpreter(path); err != nil {
		return "", err
	}
	return path, nil
}

// binfmtTarget describes how to recognize one ELF architecture.
type binfmtTarget struct {
	machine   uint16 // ELF e_machine
	bigEndian bool
}

// binfmtTargets lists the architectures with a matching qemu-<name>-static
// tool. MIPS 32- and 64-bit binaries share e_machine; a 64-bit target only
// produces 64-bit binaries, so matching e_machine is enough.
var binfmtTargets = map[string]binfmtTarget{
	"aarch64":  {machine: 183},
	"mips64":   {machine: 8, bigEndian: true},
	"mips64el": {machine: 8},
	"ppc64":    {machine: 21, bigEndian: true},
	"ppc64le":  {machine: 21},
}

// binfmtWrapperScript mounts a private binfmt_misc and registers qemu. The
// registration uses literal \xHH text; raw NUL bytes truncate the kernel parser.
func binfmtWrapperScript(processor, emulator string) (string, error) {
	target, ok := binfmtTargets[processor]
	if !ok {
		return "", fmt.Errorf("cannot register qemu binfmt for target processor %q", processor)
	}
	if err := validateBinfmtInterpreter(emulator); err != nil {
		return "", err
	}
	magic := binfmtMagic(target)
	registration := fmt.Sprintf(":qemu-%s:M:18:%s:%s:%s:P", processor, magic, binfmtMask, emulator)
	return "#!/bin/sh\n" +
		"set -e\n" +
		"mount -t binfmt_misc binfmt_misc /proc/sys/fs/binfmt_misc\n" +
		"printf '%s\\n' '" + registration + "' > /proc/sys/fs/binfmt_misc/register\n" +
		"exec \"$@\"\n", nil
}

// binfmtMagic matches the ELF e_machine field at offset 18, so only target
// binaries are emulated.
func binfmtMagic(target binfmtTarget) string {
	machine := target.machineBytes()
	return escapeBytes(machine[:])
}

// binfmtMask compares both e_machine bytes.
const binfmtMask = `\xff\xff`

func (t binfmtTarget) machineBytes() [2]byte {
	if t.bigEndian {
		return [2]byte{byte(t.machine >> 8), byte(t.machine)}
	}
	return [2]byte{byte(t.machine), byte(t.machine >> 8)}
}

func escapeBytes(values []byte) string {
	var b strings.Builder
	for _, value := range values {
		fmt.Fprintf(&b, `\x%02x`, value)
	}
	return b.String()
}

// maxBinfmtInterpreterLen is the kernel limit for the registration interpreter.
const maxBinfmtInterpreterLen = 127

func validateBinfmtInterpreter(path string) error {
	if strings.ContainsAny(path, ":'\n\r") {
		return fmt.Errorf("interpreter path %q contains a quote, colon or newline", path)
	}
	if len(path) > maxBinfmtInterpreterLen {
		return fmt.Errorf("interpreter path %q exceeds the binfmt_misc limit of %d bytes, use a shorter workspace path",
			path, maxBinfmtInterpreterLen)
	}
	return nil
}

func formatPythonPackage(spec string) (string, error) {
	name, version, ok := strings.Cut(strings.TrimSpace(spec), "@")
	name, version = strings.TrimSpace(name), strings.TrimSpace(version)

	if !ok || name == "" || version == "" {
		return "", fmt.Errorf("invalid python package spec %q, it should be like name@version", spec)
	}
	return name + "==" + version, nil
}

func wheelhouseHasFiles(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			return true
		}
	}
	return false
}

func cpythonMinorVersion(dependencies []string) string {
	for _, dependency := range dependencies {
		name, version, ok := strings.Cut(dependency, "@")
		if !ok || (name != "cpython" && name != "cpython2") {
			continue
		}
		return minorVersion(version)
	}
	return ""
}

func minorVersion(version string) string {
	parts := strings.Split(version, ".")
	if len(parts) >= 2 {
		return parts[0] + "." + parts[1]
	}
	return version
}
