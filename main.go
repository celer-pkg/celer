package main

import (
	"errors"
	"os"

	"github.com/celer-pkg/celer/cmds"
	"github.com/celer-pkg/celer/internal/logger"
)

func main() {
	if err := cmds.Register(); err != nil {
		if !errors.Is(err, logger.ErrSilent) {
			logger.PrintError(err, "Failed to execute command, run 'celer help' for usage information.")
		}
		os.Exit(1)
	}
}
