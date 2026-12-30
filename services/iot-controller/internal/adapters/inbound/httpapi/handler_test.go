package httpapi

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/qwatrix69/mops_iot/services/iot-controller/internal/application"
	"github.com/qwatrix69/mops_iot/services/iot-controller/internal/domain"
)

type acceptor struct {
	calls int
	err   error
}

func (a *acceptor) AcceptTelemetry(_ context.Context, p domain.Packet) (application.Receipt, error) {
	a.calls++
	return application.Receipt{Sequence: 1, Duplicate: a.calls > 1}, a.err
}

func TestHTTP(t *testing.T) {
	a := &acceptor{}
	h, err := New(a)
	if err != nil {
		t.Fatal(err)
	}
	const body = `{"packetId":"p","deviceId":"42","measuredAt":"2026-12-14T00:00:00Z","measurements":{"A":6}}`
	check := func(data, media string, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", "/v1/telemetry", strings.NewReader(data))
		r.Header.Set("Content-Type", media)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("got %d want %d", w.Code, want)
		}
		if want < 300 && strings.TrimSpace(w.Body.String()) != `{"packetId":"p","sequence":1}` {
			t.Fatal(w.Body)
		}
	}
	const json = "application/json"
	check(body, "text/plain", 415)
	check(body+body, json, 400)
	for _, duplicate := range []string{
		`"measurements":{"A":6},"measurements":{"B":1}`,
		`"measurements":{"A":6,"\u0041":5}`,
		`"deviceId":"7","measurements":{"A":6}`,
	} {
		check(strings.Replace(body, `"measurements":{"A":6}`, duplicate, 1), json, 400)
	}
	check(strings.Repeat("x", 1<<20+1), json, 413)
	for _, bad := range []string{"{}", strings.Replace(body, "12-14", "15-14", 1), strings.Replace(body, `"42"`, "42", 1), strings.Replace(body, `"A":6`, `"A":"6"`, 1), strings.Replace(body, `"A":6`, "", 1), strings.Replace(body, "{", `{"seq":1,`, 1)} {
		check(bad, json, 422)
	}
	if a.calls != 0 {
		t.Fatal("invalid packet reached application")
	}
	check(body, json+"; charset=utf-8", 201)
	check(body, json, 200)
	a.err = domain.ErrConflict
	check(body, json, 409)
	a.err = errors.New("offline")
	check(body, json, 503)
}
