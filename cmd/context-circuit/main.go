package main

import (
	"context"
	"os"
	"os/signal"
	"strings"

	"github.com/kaotypr/context-circuit-source/internal/cc/app"
	"github.com/kaotypr/context-circuit-source/internal/cli"
)

var version = "3.0.0-dev"

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	args := os.Args[1:]
	// A build labelled 2.x (the release assembly until it switches to 3.0) is
	// the 2.6 CLI; only a 3.x build routes to the v3 commands.
	if strings.HasPrefix(version, "3.") && app.Handles(args) {
		os.Exit(app.Run(ctx, args, &app.Env{Out: os.Stdout, Err: os.Stderr, Version: version}))
	}
	// Commands not yet ported to v3 (agent, extension, worktree, template
	// export) still run the 2.6 code.
	os.Exit(cli.Run(ctx, args, os.Stdout, os.Stderr, version))
}
