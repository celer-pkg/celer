package cmds

import (
	"strings"

	"github.com/celer-pkg/celer/configs"
	"github.com/celer-pkg/celer/internal/dirs"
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
	Short: "A lightweight C/C++ package manager driven by TOML.",
	Run: func(cmd *cobra.Command, args []string) {
		cmd.Println("┌─────────────────────────────────────────────────────────────┐")
		cmd.Println("│ Celer: A lightweight C/C++ package manager driven by TOML.  │")
		cmd.Println("│ Manage C/C++ libraries with simple, declarative port files. │")
		cmd.Println("└─────────────────────────────────────────────────────────────┘")
		cmd.Println("Run `celer --help` to see available commands.")
	},
	ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		var commands = []string{"version", "client", "init", "create", "configure", "install", "remove", "integrate", "update", "strip"}
		var suggestions = []string{}

		for _, c := range commands {
			if strings.HasPrefix(strings.ToLower(c), strings.ToLower(toComplete)) {
				suggestions = append(suggestions, c)
			}
		}

		// Return filtered commands.
		if len(suggestions) == 0 {
			return commands, cobra.ShellCompDirectiveNoFileComp
		}

		// Return all available commands.
		return suggestions, cobra.ShellCompDirectiveNoFileComp
	},
	// Hide competion command.
	CompletionOptions: cobra.CompletionOptions{
		DisableDefaultCmd: true,
	},
}

// Execute register all commands and executes the command.
func Execute() error {
	// Hold the workspace lock for the process lifetime so a concurrently starting celer process
	// will not wipe this process's active staging/files dirs.
	if dirs.HasWorkspace {
		unlock, locked, err := dirs.AcquireLock()
		if err != nil {
			logger.PrintWarning("failed to acquire workspace lock -> %v", err)
		} else if locked {
			defer unlock()

			// Clean tmp data from previous crashed runs.
			if err := dirs.CleanTmp(); err != nil {
				logger.PrintWarning("failed to clean workspace tmp dir -> %v", err)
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
		&AutoremoveCmd{},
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
