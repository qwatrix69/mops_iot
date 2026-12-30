package rabbitmq

import (
	"strings"
	"testing"
)

const sample = `{"type":"TelemetryAccepted.v1","sequence":1,"acceptedAt":"2026-12-14T09:00:10.050Z","packet":{"packetId":"p1","deviceId":"42","measuredAt":"2026-12-14T09:00:10.000Z","measurements":{"A":6}}}`

func TestDecode(t *testing.T) {
	s, err := schema()
	if err != nil {
		t.Fatal(err)
	}
	p, err := decode(s, []byte(sample))
	if err != nil || p.Sequence != 1 || p.PacketID != "p1" || p.Device != "42" || p.Measurements["A"] != 6 {
		t.Fatalf("%+v %v", p, err)
	}
	for _, bad := range []string{"{", sample + sample,
		strings.Replace(sample, `"A":6`, `"A":6,"\u0041":5`, 1),
		strings.Replace(sample, `"sequence":1`, `"sequence":1,"sequence":2`, 1),
		strings.Replace(sample, ".v1", ".v2", 1), strings.Replace(sample, "2026-12", "2026-13", 1), strings.Replace(sample, `"A":6`, `"A":"6"`, 1), strings.Replace(sample, `"sequence":1`, `"sequence":0`, 1)} {
		if _, err := decode(s, []byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}
