package main

import (
	"log/slog"
	"os"

	"github.com/qwatrix69/mops_iot/internal/health"
)

func main() {
	if err := health.Run("rule-engine", "127.0.0.1:8082"); err != nil {
		slog.Error("service stopped", "error", err)
		os.Exit(1)
	}
}
