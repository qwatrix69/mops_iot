package main

import (
	"log/slog"
	"os"

	"github.com/qwatrix69/mops_iot/internal/health"
)

func main() {
	if err := health.Run("data-simulator", "127.0.0.1:8081"); err != nil {
		slog.Error("service stopped", "error", err)
		os.Exit(1)
	}
}
