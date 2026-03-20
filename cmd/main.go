package main

import (
	"log/slog"
	"os"
	"strings"

	"github.com/Rikonardo/meshmud/cmd/start_daemon"
	"github.com/samber/lo"
)

var commands = map[string]func() int{
	"start-daemon": start_daemon.StartDaemon,
}

func main() {
	if len(os.Args) < 2 {
		slog.Error("no command provided, valid commands are: " + strings.Join(lo.Keys(commands), ", "))
		return
	}

	if cmdFunc, exists := commands[os.Args[1]]; exists {
		os.Exit(cmdFunc())
	}

	slog.Error("unknown command, valid commands are: " + strings.Join(lo.Keys(commands), ", "))
}
