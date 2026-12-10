package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
)

func TestChannelDeliveriesAreServedNewestFirst(t *testing.T) {
	s, st := newTokenTestServer(t)
	ctx := context.Background()

	channelID, err := st.CreateChannel(ctx, model.NotificationChannel{
		Name: "hook", Type: model.ChannelWebhook, Enabled: true,
		Config: json.RawMessage(`{"url":"https://example.com/hook"}`),
	})
	if err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}
	now := time.Now().UTC()
	for i := 0; i < 3; i++ {
		if err := st.RecordNotificationDelivery(ctx, model.NotificationDelivery{
			ChannelID: channelID, MonitorID: 1, EventType: string(model.EventDown),
			At: now.Add(time.Duration(i) * time.Minute), Attempts: i + 1, OK: false,
			Error: "404 from the provider",
		}); err != nil {
			t.Fatalf("RecordNotificationDelivery: %v", err)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/channels/1/deliveries?limit=2", nil)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	s.handleChannelDeliveries(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Deliveries []model.NotificationDelivery `json:"deliveries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Deliveries) != 2 {
		t.Fatalf("limit ignored: %d rows", len(body.Deliveries))
	}
	if body.Deliveries[0].Attempts != 3 {
		t.Errorf("newest first, got %+v", body.Deliveries[0])
	}
	if body.Deliveries[0].Error != "404 from the provider" {
		t.Errorf("the provider's answer should be visible, got %q", body.Deliveries[0].Error)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/channels/1/deliveries?limit=zero", nil)
	req.SetPathValue("id", "1")
	rec = httptest.NewRecorder()
	s.handleChannelDeliveries(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("a bad limit must be rejected, got %d", rec.Code)
	}
}
