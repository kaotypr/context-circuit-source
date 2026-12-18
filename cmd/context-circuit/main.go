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
	// A build labelled 2.x is the 2.6 CLI. A 3.x build runs the v3 commands,
	// except in a workspace still on 2.6: there the 2.6 code hands off to the
	// CLI the workspace pins, so a newer CLI on the PATH does not lock a
	// person out of a workspace their team has not moved yet.
	if strings.HasPrefix(version, "3.") && !app.For26(args) {
		os.Exit(app.Run(ctx, args, &app.Env{Out: os.Stdout, Err: os.Stderr, Version: version}))
	}
	os.Exit(cli.Run(ctx, args, os.Stdout, os.Stderr, version))
}
