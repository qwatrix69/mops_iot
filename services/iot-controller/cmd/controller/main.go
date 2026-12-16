package main

import (
	"log/slog"
	"os"

	"github.com/qwatrix69/mops_iot/internal/health"
)

func main() {
	if err := health.Run("iot-controller", "127.0.0.1:8080"); err != nil {
		slog.Error("service stopped", "error", err)
		os.Exit(1)
	}
}
