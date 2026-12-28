// Command gocasso visualizes Terraform infrastructure as architecture diagrams.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/0xnyn/gocasso/internal/cli"
)

// patience is how long an interrupted command may take to stop Terraform and
// clean up. After that a second interrupt ends the process at once.
const patience = 5 * time.Second

func main() {
	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) { // nohup
		signals = append(signals, syscall.SIGHUP)
	}
	ctx, stop := signal.NotifyContext(context.Background(), signals...)
	context.AfterFunc(ctx, func() { time.AfterFunc(patience, stop) })
	os.Exit(cli.Main(ctx, os.Args[1:], os.Stdout, os.Stderr))
}
