// Package contracts embeds the wire contract shared by service adapters.
package contracts

import (
	_ "embed"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed telemetry.v1.schema.json
var TelemetryV1 string

// Compile selects the contract for one transport boundary at startup.
func Compile(definition string) (*jsonschema.Schema, error) {
	const url = "https://mops.local/telemetry.v1.schema.json"
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(TelemetryV1))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	if err := c.AddResource(url, doc); err != nil {
		return nil, err
	}
	return c.Compile(url + "#/$defs/" + definition)
}
