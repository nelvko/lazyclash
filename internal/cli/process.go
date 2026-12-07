package cli

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

// Run handles process signals for the product and the isolated CLI fixture.
func Run(home, name string, args []string) int {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)

	done := make(chan error, 1)
	go func() { done <- executeInstance(ctx, home, name, args) }()
	select {
	case err := <-done:
		return ExitCode(err)
	case sig := <-signals:
		cancel()
		<-done // Allow commands to finish rollback and restore the terminal.
		return 128 + int(sig.(syscall.Signal))
	}
}
