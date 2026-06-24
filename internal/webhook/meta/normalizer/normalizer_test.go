package normalizer_test

import (
	"testing"

	sharedevents "github.com/omnichannel/omni-chan-v2/shared/events"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/webhook/meta/normalizer"
)

const capturedMetaWebhookBody = `{"object":"whatsapp_business_account","entry":[{"id":"102272935850838","changes":[{"value":{"messaging_product":"whatsapp","metadata":{"display_phone_number":"6282113389840","phone_number_id":"106996032038671"},"contacts":[{"profile":{"name":"YoShandy"},"wa_id":"6282288812003"}],"messages":[{"from":"6282288812003","id":"wamid.HBgNNjI4MjI4ODgxMjAwMxUCABIYIEFDQzk2QUQ0RjNERTg3RDAwRURGQzE1NTlDNDUwRTNGAA==","timestamp":"1781251089","text":{"body":"Halo"},"type":"text"}]},"field":"messages"}]}]}`

func TestNormalizeInboundMessage(t *testing.T) {
	events, err := normalizer.Normalize([]byte(capturedMetaWebhookBody))
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("events=%d", len(events))
	}
	if events[0].Type != sharedevents.TypeMessageReceived {
		t.Fatalf("type=%s", events[0].Type)
	}
	if events[0].Metadata["wamid"] == "" {
		t.Fatal("missing wamid")
	}
}

func TestIdempotencyKeyMessage(t *testing.T) {
	ev := sharedevents.CanonicalEvent{
		Type: sharedevents.TypeMessageReceived,
		Metadata: map[string]string{"wamid": "wamid-1"},
	}
	key := normalizer.IdempotencyKey(ev)
	if key != "meta:message:wamid-1" {
		t.Fatalf("key=%s", key)
	}
}

const statusWebhookBody = `{"object":"whatsapp_business_account","entry":[{"id":"waba","changes":[{"value":{"metadata":{"phone_number_id":"phone-1"},"statuses":[{"id":"wamid-1","status":"delivered","timestamp":"1781251089","recipient_id":"6281"}]},"field":"messages"}]}]}`

func TestNormalizeStatus(t *testing.T) {
	events, err := normalizer.Normalize([]byte(statusWebhookBody))
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(events) != 1 || events[0].Type != sharedevents.TypeMessageStatusDelivered {
		t.Fatalf("events=%+v", events)
	}
}
