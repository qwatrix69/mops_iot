package httpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/qwatrix69/mops_iot/services/data-simulator/internal/application"
	"github.com/qwatrix69/mops_iot/services/data-simulator/internal/domain"
)

type Sink struct {
	endpoint string
	client   *http.Client
}

func New(endpoint string, timeout time.Duration, parallel int) (*Sink, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || timeout <= 0 || parallel <= 0 {
		return nil, fmt.Errorf("invalid endpoint, timeout or concurrency")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = parallel
	transport.MaxIdleConns = parallel
	return &Sink{endpoint, &http.Client{Timeout: timeout, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (s *Sink) Close() { s.client.CloseIdleConnections() }

func (s *Sink) Send(ctx context.Context, p domain.Packet) error {
	body, err := json.Marshal(map[string]any{"packetId": p.ID, "deviceId": p.Device, "measuredAt": p.MeasuredAt.UTC(), "measurements": map[string]int{"A": p.A}})
	if err != nil {
		return fmt.Errorf("%w: %v", application.ErrRejected, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%w: %v", application.ErrRejected, err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if err != nil {
		return err
	}
	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated:
		var receipt struct {
			PacketID string
			Sequence int64
		}
		if json.Unmarshal(data, &receipt) != nil || receipt.PacketID != p.ID || receipt.Sequence < 1 {
			return fmt.Errorf("invalid receipt for %s", p.ID)
		}
		return nil
	case 408, 429, 500, 502, 503, 504:
		return fmt.Errorf("temporary HTTP %d", resp.StatusCode)
	default:
		return fmt.Errorf("%w: HTTP %d", application.ErrRejected, resp.StatusCode)
	}
}
