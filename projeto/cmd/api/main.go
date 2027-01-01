// Command api sobe o serviço de cotação de seguros.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"insurance-quote-service/internal/app"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := app.Run(ctx)
	stop() // os.Exit não executa defers
	if err != nil {
		slog.Error("service stopped", "error", err)
		os.Exit(1)
	}
}
