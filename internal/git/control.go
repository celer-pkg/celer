package git

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/celer-pkg/celer/internal/cmd"
	"github.com/celer-pkg/celer/internal/errors"
	"github.com/celer-pkg/celer/internal/fileio"
)

// UpdateSubmodules update git submodules.
func UpdateSubmodules(title, repoDir string) error {
	if !fileio.PathExists(repoDir) {
		return errors.ErrDirNotExist
	}
	if !fileio.PathExists(filepath.Join(repoDir, ".git")) {
		return errors.ErrNotGitDir
	}

	if !fileio.PathExists(filepath.Join(repoDir, ".gitmodules")) {
		return nil
	}

	commands := []string{
		"git -c core.autocrlf=false submodule sync --recursive",          // sync repo url from .gitmodules to .git/config
		"git -c core.autocrlf=false submodule update --init --recursive", // clone all submodule repo
	}
	executor := cmd.NewExecutor(title, strings.Join(commands, " && "))
	executor.SetWorkDir(repoDir)
	if output, err := executor.ExecuteOutputLive(); err != nil {
		return fmt.Errorf("failed to update submodules: %s -> %w", output, err)
	}
	return nil
}

// UpdateRepo update git repo.
func UpdateRepo(target, repoDir, repoUrl, repoRef string, force bool) error {
	if !fileio.PathExists(repoDir) {
		return errors.ErrDirNotExist
	}
	if !fileio.PathExists(filepath.Join(repoDir, ".git")) {
		return errors.ErrNotGitDir
	}

	// RepoUrl is mandatory for check if url changed.
	if repoUrl == "" {
		return fmt.Errorf("repo url is not specified")
	}

	// Check if repo is modified.
	modified, err := IsModified(repoDir)
	if err != nil {
		return err
	}
	if modified {
		if !force {
			return fmt.Errorf("repository has local modifications, update is skipped - you can update forcibly with -f/--force")
		}
	}

	// Get repo URL.
	localRepoUrl, err := GetRepoUrl(repoDir)
	if err != nil {
		return err
	}

	// Change remote url if changed.
	if localRepoUrl != repoUrl {
		if err := ChangeRemoteUrl(repoDir, repoUrl); err != nil {
			return nil
		}
	}

	// Fetch and prune before resolving the ref, so a branch deleted upstream is gone
	// locally instead of being checked out from a stale origin/<branch>.
	if err := fetchPrune(repoDir); err != nil {
		return fmt.Errorf("failed to fetch '%s' -> %w", target, err)
	}

	// Get default branch if repoRef is empty.
	if repoRef == "" {
		branch, err := GetDefaultBranch(target, repoDir)
		if err != nil {
			return err
		}
		repoRef = branch
	}

	// Update to a specific commit hash: fetch then hard-reset.
	if CheckIsCommitHash(repoRef) {
		if err := HardReset(repoDir, repoRef); err != nil {
			return fmt.Errorf("failed to update %s to commit '%s' -> %w", target, repoRef, err)
		}
		return nil
	}

	// Update to branch.
	isBranch, err := CheckIfRemoteBranch(target, repoUrl, repoRef)
	if err != nil {
		return err
	}
	if isBranch {
		commands := []string{
			"git reset --hard",
			"git clean -ffdx",
			"git fetch origin " + repoRef,
			"git checkout -B " + repoRef + " origin/" + repoRef,
			"git pull origin " + repoRef,
		}
		commandLine := strings.Join(commands, " && ")
		executor := cmd.NewExecutor("[update "+target+"]", commandLine)
		executor.SetWorkDir(repoDir)
		if output, err := executor.ExecuteOutputLive(); err != nil {
			return fmt.Errorf("failed to update '%s' to '%s' -> %s -> %w", target, repoRef, output, err)
		}
		return nil
	}

	// Update to tag.
	isTag, err := CheckIfRemoteTag(target, repoUrl, repoRef)
	if err != nil {
		return err
	}
	if isTag {
		// Delete local tag if exists (ignore error if not exists)
		deleteTagCmd := "git tag -d " + repoRef
		deleteExecutor := cmd.NewExecutor("", deleteTagCmd)
		deleteExecutor.SetWorkDir(repoDir)
		deleteExecutor.Execute() // Ignore error, tag may not exist.

		// Fetch and checkout tag
		commands := []string{
			"git reset --hard",
			"git clean -ffdx",
			"git fetch origin tag " + repoRef,
			"git checkout -f " + repoRef,
		}

		commandLine := strings.Join(commands, " && ")
		executor := cmd.NewExecutor("[update "+target+"]", commandLine)
		executor.SetWorkDir(repoDir)
		if output, err := executor.ExecuteOutputLive(); err != nil {
			return fmt.Errorf("failed to update '%s' to '%s' -> %s -> %w", target, repoRef, output, err)
		}
		return nil
	}

	return fmt.Errorf("invalid repo ref %s for %s", repoRef, target)
}

// CherryPick cherry-pick patches.
func CherryPick(title, repoDir string, patches []string) error {
	if !fileio.PathExists(repoDir) {
		return errors.ErrDirNotExist
	}
	if !fileio.PathExists(filepath.Join(repoDir, ".git")) {
		return errors.ErrNotGitDir
	}

	// Change to source dir to execute git command.
	if err := os.Chdir(repoDir); err != nil {
		return err
	}

	var commands []string
	commands = append(commands, "git fetch origin")

	for _, patch := range patches {
		commands = append(commands, "git cherry-pick "+patch)
	}

	commandLine := strings.Join(commands, " && ")
	executor := cmd.NewExecutor(title, commandLine)
	executor.SetWorkDir(repoDir)
	if output, err := executor.ExecuteOutputLive(); err != nil {
		return fmt.Errorf("%s -> %w", output, err)
	}

	return nil
}

// Rebase rebase patches.
func Rebase(title, repoRef, repoDir string, rebaseRefs []string) error {
	if !fileio.PathExists(repoDir) {
		return errors.ErrDirNotExist
	}
	if !fileio.PathExists(filepath.Join(repoDir, ".git")) {
		return errors.ErrNotGitDir
	}

	// Change to source dir to execute git command.
	if err := os.Chdir(repoDir); err != nil {
		return err
	}

	var commands []string
	commands = append(commands, "git fetch origin")

	for _, rebaseRef := range rebaseRefs {
		commands = append(commands, "git checkout "+rebaseRef)
		commands = append(commands, "git rebase "+repoRef)
	}

	commandLine := strings.Join(commands, " && ")
	executor := cmd.NewExecutor(title, commandLine)
	executor.SetWorkDir(repoDir)
	if output, err := executor.ExecuteOutputLive(); err != nil {
		return fmt.Errorf("%s -> %w", output, err)
	}

	return nil
}

// HardReset hard resets the repo to the given commit and cleans untracked files.
// If the commit is not available locally, it fetches from origin first.
func HardReset(repoDir, commit string) error {
	if !fileio.PathExists(repoDir) {
		return errors.ErrDirNotExist
	}
	if !fileio.PathExists(filepath.Join(repoDir, ".git")) {
		return errors.ErrNotGitDir
	}

	nameVersion := filepath.Base(filepath.Dir(repoDir))
	title := fmt.Sprintf("[reset %s]", nameVersion)

	execute := func(args ...string) error {
		executor := cmd.NewExecutor(title, "git", args...)
		executor.SetWorkDir(repoDir)
		if output, err := executor.ExecuteOutputLive(); err != nil {
			return fmt.Errorf("%s -> %w", output, err)
		}
		return nil
	}

	// Try reset directly — commit may already be local.
	if err := execute("reset", "--hard", commit); err != nil {
		// Commit not found locally, fetch and retry.
		if err := execute("fetch", "origin"); err != nil {
			return fmt.Errorf("failed to fetch origin for '%s' -> %w", nameVersion, err)
		}
		if err := execute("reset", "--hard", commit); err != nil {
			return fmt.Errorf("failed to reset --hard '%s' to '%s' -> %w", nameVersion, commit, err)
		}
	}

	if err := execute("clean", "-ffdx"); err != nil {
		return fmt.Errorf("failed to clean '%s' -> %w", nameVersion, err)
	}

	return nil
}

// ApplyPatch apply git patch.
func ApplyPatch(nameVersion, repoDir, patchFile string) error {
	if !fileio.PathExists(repoDir) {
		return errors.ErrDirNotExist
	}
	if !fileio.PathExists(filepath.Join(repoDir, ".git")) {
		return errors.ErrNotGitDir
	}

	// Check if the patch is already applied by attempting to reverse-apply it.
	// --reverse --check succeeds (no files changed) only if the patch is already
	// applied, which means we can skip.
	title := fmt.Sprintf("[check patch: %s]", nameVersion)
	checkArgs := []string{"apply", "--reverse", "--check", patchFile}
	checkExecutor := cmd.NewExecutor(title, "git", checkArgs...)
	checkExecutor.SetWorkDir(repoDir)
	if _, err := checkExecutor.ExecuteOutputLive(); err == nil {
		// Reverse apply succeeded → patch is already applied.
		return nil
	}

	// Read the first few lines of the file to check for Git patch features.
	file, err := os.Open(patchFile)
	if err != nil {
		return err
	}
	defer file.Close()

	var gitBatch bool
	scanner := bufio.NewScanner(file)
	for range 10 {
		if !scanner.Scan() {
			break
		}
		line := scanner.Text()

		// If you find Git patch features such as "From " or "Subject: "
		if strings.HasPrefix(line, "diff --git ") {
			gitBatch = true
			break
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}

	if gitBatch {
		title := fmt.Sprintf("[apply patch: %s]", nameVersion)
		args := []string{"apply", "--ignore-space-change", "--ignore-whitespace", "-v", patchFile}
		executor := cmd.NewExecutor(title, "git", args...)
		executor.SetWorkDir(repoDir)
		if output, err := executor.ExecuteOutputLive(); err != nil {
			return fmt.Errorf("failed to apply patch for '%s' -> %s -> %w", nameVersion, output, err)
		}
	} else {
		// Others, assume it's a regular patch file.
		title := fmt.Sprintf("[apply patch: %s]", nameVersion)
		executor := cmd.NewExecutor(title, "patch", "-Np1", "-i", patchFile)
		executor.SetWorkDir(repoDir)
		output, err := executor.ExecuteOutputLive()
		if err != nil {
			// patch may fail because the patch was already applied:
			// (git apply --reverse --check above missed it due to whitespace/line-ending differences).
			// we needto treat this kind of error as success.
			if strings.Contains(output, "already applied") ||
				strings.Contains(output, "Reversed") {
				return nil
			}
			return fmt.Errorf("failed to apply patch for '%s' -> %s -> %w", nameVersion, output, err)
		}
	}

	return nil
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	if err == nil {
		return true
	}
	return !os.IsNotExist(err)
}

var commitHashPattern = regexp.MustCompile(`^[a-fA-F0-9]{7,40}$`)

// CheckIsCommitHash check if a valid git commit hash, booth short hash and long hash can be supported.
func CheckIsCommitHash(hash string) bool {
	return commitHashPattern.MatchString(strings.TrimSpace(hash))
}
