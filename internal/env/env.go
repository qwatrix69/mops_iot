// Package env provides defaults for optional process settings.
package env

import "os"

func Or(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
