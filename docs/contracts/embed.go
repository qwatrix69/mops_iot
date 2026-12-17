// Package contracts embeds the wire contract shared by service adapters.
package contracts

import _ "embed"

//go:embed telemetry.v1.schema.json
var TelemetryV1 string
