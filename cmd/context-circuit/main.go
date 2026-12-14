package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/kaotypr/context-circuit-source/internal/cc/app"
)

var version = "3.0.0-dev"

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	os.Exit(app.Run(ctx, os.Args[1:], &app.Env{Out: os.Stdout, Err: os.Stderr, Version: version}))
}
