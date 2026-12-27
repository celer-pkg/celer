package cmds

import (
	"strings"

	"github.com/celer-pkg/celer/configs"
	"github.com/celer-pkg/celer/internal/dirs"
	"github.com/celer-pkg/celer/internal/lock"
	"github.com/celer-pkg/celer/internal/logger"

	"github.com/spf13/cobra"
)

// Command implementations are exported types: the integration tests, which live
// in package integration, build one command and drive it directly, while the
// celer binary registers all of them through Execute.
//
// Interface for command.
type Command interface {
	Command(celer *configs.Celer) *cobra.Command
}

var rootCmd = &cobra.Command{
	Use:   "celer",
	Short: "A declarative, CMake-enhanced C/C++ package manager.",
	Run: func(cmd *cobra.Command, args []string) {
		cmd.Println("┌─────────────────────────────────────────────────────────────┐")
		cmd.Println("│ Celer: A lightweight C/C++ package manager driven by TOML.  │")
		cmd.Println("│ Manage C/C++ libraries with simple, declarative port files. │")
		cmd.Println("└─────────────────────────────────────────────────────────────┘")
		cmd.Println("Run `celer --help` to see available commands.")
	},
	ValidArgsFunction: completeCommands,
	// Hide competion command.
	CompletionOptions: cobra.CompletionOptions{
		DisableDefaultCmd: true,
	},
}

// completeCommands builds shell completion from the commands actually registered on cmd.
func completeCommands(cmd *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	var commands []string
	for _, cmd := range cmd.Commands() {
		if cmd.IsAvailableCommand() {
			commands = append(commands, cmd.Name())
		}
	}

	var suggestions []string
	lower := strings.ToLower(toComplete)
	for _, cmd := range commands {
		if strings.HasPrefix(strings.ToLower(cmd), lower) {
			suggestions = append(suggestions, cmd)
		}
	}
	if len(suggestions) == 0 {
		return commands, cobra.ShellCompDirectiveNoFileComp
	}
	return suggestions, cobra.ShellCompDirectiveNoFileComp
}

// Register register all commands and executes the command.
func Register() error {
	// Hold the workspace lock for the process lifetime so a concurrently starting celer process
	// will not wipe this process's active staging/files dirs.
	if dirs.HasWorkspace {
		unlock, locked, err := lock.Acquire()
		if err != nil {
			logger.PrintWarning("Failed to acquire workspace lock -> %v.", err)
		} else if locked {
			defer unlock()

			// Clean tmp data from previous crashed runs.
			if err := dirs.CleanTmp(); err != nil {
				logger.PrintWarning("Failed to clean workspace tmp dir -> %v.", err)
			}
		}
	}

	commands := []Command{
		&VersionCmd{},
		&ClientCmd{},
		&InitCmd{},
		&UpdateCmd{},
		&CreateCmd{},
		&ConfigureCmd{},
		&InstallCmd{},
		&RemoveCmd{},
		&IntegrateCmd{},
		&DeployCmd{},
		&TreeCmd{},
		&CleanCmd{},
		&ReverseCmd{},
		&SearchCmd{},
		&StripCmd{},
	}

	// Create celer but init it in command.
	celer := configs.NewCeler()

	// Register commands.
	for _, cmd := range commands {
		rootCmd.AddCommand(cmd.Command(celer))
	}

	return rootCmd.Execute()
}
