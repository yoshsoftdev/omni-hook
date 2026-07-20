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

func TestNormalizeInstagramReplyAndStoryMention(t *testing.T) {
	body := `{
  "object":"instagram",
  "entry":[{
    "id":"17841474159701018",
    "messaging":[{
      "sender":{"id":"232323232"},
      "recipient":{"id":"17841474159701018"},
      "timestamp":1569263646,
      "message":{
        "mid":"mid.story.1",
        "reply_to":{"mid":"mid.parent.1","story":{"id":"story-1","url":"https://cdn/story.jpg"}}
      }
    },{
      "sender":{"id":"232323232"},
      "recipient":{"id":"17841474159701018"},
      "timestamp":1569263647,
      "message":{
        "mid":"mid.story.2",
        "attachments":[{"type":"story_mention","payload":{"url":"https://cdn/mention.jpg"}}]
      }
    }]
  }]
}`
	events, err := normalizer.Normalize([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
	var first sharedevents.MetaMessagePayload
	if err := json.Unmarshal(events[0].Payload, &first); err != nil {
		t.Fatal(err)
	}
	if first.MessageType != "story_reply" {
		t.Fatalf("first message_type = %q", first.MessageType)
	}
	if first.ReplyToWAMID != "mid.parent.1" {
		t.Fatalf("first reply_to_wamid = %q", first.ReplyToWAMID)
	}
	var second sharedevents.MetaMessagePayload
	if err := json.Unmarshal(events[1].Payload, &second); err != nil {
		t.Fatal(err)
	}
	if second.MessageType != "story_mention" {
		t.Fatalf("second message_type = %q", second.MessageType)
	}
}

func TestNormalizeInstagramPostAndReelPreferRichType(t *testing.T) {
	body := `{
  "object":"instagram",
  "entry":[{
    "id":"17841474159701018",
    "messaging":[{
      "sender":{"id":"232323232"},
      "recipient":{"id":"17841474159701018"},
      "timestamp":1569263646,
      "message":{
        "mid":"mid.share.1",
        "attachments":[
          {"type":"share","payload":{"url":"https://lookaside.fbsbx.com/legacy"}},
          {"type":"ig_post","payload":{"url":"https://www.instagram.com/p/ABC/","title":"Hello"}}
        ]
      }
    },{
      "sender":{"id":"232323232"},
      "recipient":{"id":"17841474159701018"},
      "timestamp":1569263647,
      "message":{
        "mid":"mid.reel.1",
        "attachments":[{"type":"ig_reel","payload":{"url":"https://www.instagram.com/reel/XYZ/","title":"Reel"}}]
      }
    }]
  }]
}`
	events, err := normalizer.Normalize([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
	var first sharedevents.MetaMessagePayload
	if err := json.Unmarshal(events[0].Payload, &first); err != nil {
		t.Fatal(err)
	}
	if first.MessageType != "ig_post" {
		t.Fatalf("first message_type = %q", first.MessageType)
	}
	var second sharedevents.MetaMessagePayload
	if err := json.Unmarshal(events[1].Payload, &second); err != nil {
		t.Fatal(err)
	}
	if second.MessageType != "ig_reel" {
		t.Fatalf("second message_type = %q", second.MessageType)
	}
}
