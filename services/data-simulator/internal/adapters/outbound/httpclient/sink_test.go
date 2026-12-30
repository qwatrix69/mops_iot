package httpclient

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/qwatrix69/mops_iot/services/data-simulator/internal/application"
	"github.com/qwatrix69/mops_iot/services/data-simulator/internal/domain"
)

func TestSink(t *testing.T) {
	for _, tc := range []struct {
		code               int
		id                 string
		accepted, rejected bool
	}{
		{201, "p", true, false}, {200, "p", true, false}, {200, "wrong", false, false}, {409, "", false, true}, {422, "", false, true}, {503, "", false, false}, {429, "", false, false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				PacketID, DeviceID string
				MeasuredAt         time.Time
				Measurements       map[string]int
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || body.DeviceID != "42" || body.PacketID != "p" || body.Measurements["A"] != 6 || body.MeasuredAt.IsZero() {
				t.Error("invalid request")
			}
			w.WriteHeader(tc.code)
			_ = json.NewEncoder(w).Encode(map[string]any{"packetId": tc.id, "sequence": 1})
		}))
		sink, err := New(server.URL, time.Second, 1)
		if err != nil {
			t.Fatal(err)
		}
		err = sink.Send(t.Context(), domain.Packet{ID: "p", Device: "42", MeasuredAt: time.Now(), A: 6})
		if (err == nil) != tc.accepted || errors.Is(err, application.ErrRejected) != tc.rejected {
			t.Errorf("%+v: %v", tc, err)
		}
		sink.Close()
		server.Close()
	}
}
