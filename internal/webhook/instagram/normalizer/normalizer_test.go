package normalizer_test

import (
	"encoding/json"
	"testing"

	sharedevents "github.com/omnichannel/omni-chan-v2/shared/events"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/webhook/instagram/normalizer"
)

const sampleInstagramWebhook = `{
  "object": "instagram",
  "entry": [{
    "id": "17841474159701018",
    "time": 1569263687,
    "messaging": [{
      "sender": {"id": "232323232"},
      "recipient": {"id": "17841474159701018"},
      "timestamp": 1569263646,
      "message": {
        "mid": "mid.123abc",
        "text": "hello world"
      }
    }]
  }]
}`

func TestNormalizeInstagramMessage(t *testing.T) {
	events, err := normalizer.Normalize([]byte(sampleInstagramWebhook))
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	ev := events[0]
	if ev.Type != sharedevents.TypeMessageReceived {
		t.Fatalf("type = %s", ev.Type)
	}
	if ev.Metadata["platform"] != "instagram" || ev.Metadata["mid"] != "mid.123abc" {
		t.Fatalf("metadata = %#v", ev.Metadata)
	}
}

func TestNormalizeInstagramEcho(t *testing.T) {
	body := `{
  "object":"instagram",
  "entry":[{
    "id":"17841474159701018",
    "messaging":[{
      "sender":{"id":"17841474159701018"},
      "recipient":{"id":"1028733076273916"},
      "timestamp":1569263646,
      "message":{"mid":"mid.echo1","text":"from ig app","is_echo":true}
    }]
  }]
}`
	events, err := normalizer.Normalize([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	ev := events[0]
	if ev.Metadata["is_echo"] != "true" {
		t.Fatalf("metadata = %#v", ev.Metadata)
	}
	var payload sharedevents.MetaMessagePayload
	if err := json.Unmarshal(ev.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if !payload.IsEcho {
		t.Fatal("expected is_echo")
	}
	if payload.ContactWAID != "1028733076273916" {
		t.Fatalf("contact = %q", payload.ContactWAID)
	}
	if payload.IGUserID != "17841474159701018" {
		t.Fatalf("ig_user_id = %q", payload.IGUserID)
	}
}
