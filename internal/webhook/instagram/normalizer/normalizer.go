package normalizer

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	sharedevents "github.com/omnichannel/omni-chan-v2/shared/events"
)

const platformInstagram = "instagram"

type instagramWebhookPayload struct {
	Object string `json:"object"`
	Entry  []struct {
		ID        string            `json:"id"`
		Time      int64             `json:"time"`
		Messaging []json.RawMessage `json:"messaging"`
	} `json:"entry"`
}

type messagingEvent struct {
	Sender    struct{ ID string } `json:"sender"`
	Recipient struct{ ID string } `json:"recipient"`
	Timestamp int64               `json:"timestamp"`
	Message   *struct {
		MID       string `json:"mid"`
		Text      string `json:"text"`
		IsEcho    bool   `json:"is_echo"`
		IsDeleted bool   `json:"is_deleted"`
		ReplyTo   *struct {
			MID   string `json:"mid"`
			Story *struct {
				ID  string `json:"id"`
				URL string `json:"url"`
			} `json:"story"`
		} `json:"reply_to"`
		Attachments []json.RawMessage `json:"attachments"`
	} `json:"message"`
}

// Normalize converts an Instagram Login webhook body into canonical events.
func Normalize(body []byte) ([]sharedevents.CanonicalEvent, error) {
	var payload instagramWebhookPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("parse instagram webhook: %w", err)
	}
	if strings.TrimSpace(payload.Object) != "" && !strings.EqualFold(payload.Object, platformInstagram) {
		return nil, fmt.Errorf("unsupported instagram webhook object %q", payload.Object)
	}

	var out []sharedevents.CanonicalEvent
	for _, entry := range payload.Entry {
		igUserID := strings.TrimSpace(entry.ID)
		for _, raw := range entry.Messaging {
			ev, err := normalizeMessagingEvent(igUserID, entry.Time, raw)
			if err != nil {
				return nil, err
			}
			if ev != nil {
				out = append(out, *ev)
			}
		}
	}
	return out, nil
}

func normalizeMessagingEvent(entryIGUserID string, entryTime int64, raw json.RawMessage) (*sharedevents.CanonicalEvent, error) {
	var evt messagingEvent
	if err := json.Unmarshal(raw, &evt); err != nil {
		return nil, err
	}
	if evt.Message == nil || strings.TrimSpace(evt.Message.MID) == "" {
		return nil, nil
	}
	if evt.Message.IsDeleted {
		return nil, nil
	}

	isEcho := evt.Message.IsEcho
	senderID := strings.TrimSpace(evt.Sender.ID)
	recipientID := strings.TrimSpace(evt.Recipient.ID)

	igUserID := strings.TrimSpace(entryIGUserID)
	if igUserID == "" {
		if isEcho {
			igUserID = senderID
		} else {
			igUserID = recipientID
		}
	}

	// Inbound: customer → business. Echo: business → customer (reply from IG app).
	contactID := senderID
	if isEcho {
		contactID = recipientID
	}
	if contactID == "" || igUserID == "" {
		return nil, nil
	}

	messageType := inferInstagramMessageType(evt.Message.Text, evt.Message.Attachments)
	replyToWAMID := ""
	if evt.Message.ReplyTo != nil {
		replyToWAMID = strings.TrimSpace(evt.Message.ReplyTo.MID)
		if strings.EqualFold(messageType, "text") && evt.Message.ReplyTo.Story != nil {
			messageType = "story_reply"
		}
	}

	rawMsg, _ := json.Marshal(evt.Message)
	occurredAt := timeFromUnix(firstNonZero(evt.Timestamp, entryTime))
	payload, _ := json.Marshal(sharedevents.MetaMessagePayload{
		Platform:    platformInstagram,
		IGUserID:    igUserID,
		WAMID:       evt.Message.MID,
		ReplyToWAMID: replyToWAMID,
		MessageType: messageType,
		From:        senderID,
		To:          recipientID,
		IsEcho:      isEcho,
		ContactWAID: contactID,
		Timestamp:   strconv.FormatInt(evt.Timestamp, 10),
		Raw:         rawMsg,
	})

	metadata := map[string]string{
		"platform":     platformInstagram,
		"ig_user_id":   igUserID,
		"mid":          evt.Message.MID,
		"message_type": messageType,
	}
	if isEcho {
		metadata["is_echo"] = "true"
	}
	if replyToWAMID != "" {
		metadata["reply_to_mid"] = replyToWAMID
	}

	return &sharedevents.CanonicalEvent{
		EventID:    uuid.NewString(),
		Provider:   sharedevents.ProviderMeta,
		Type:       sharedevents.TypeMessageReceived,
		OccurredAt: occurredAt,
		Payload:    payload,
		Metadata:   metadata,
	}, nil
}

func inferInstagramMessageType(text string, attachments []json.RawMessage) string {
	if strings.TrimSpace(text) != "" {
		return "text"
	}
	if len(attachments) == 0 {
		return "text"
	}

	preferred := ""
	for _, raw := range attachments {
		var attachment struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(raw, &attachment); err != nil {
			continue
		}
		kind := strings.ToLower(strings.TrimSpace(attachment.Type))
		if kind == "" {
			continue
		}
		switch kind {
		case "ig_post", "post", "ig_reel", "reel":
			return kind
		case "share", "fallback":
			if preferred == "" {
				preferred = kind
			}
		default:
			if preferred == "" {
				preferred = kind
			}
		}
	}
	if preferred != "" {
		return preferred
	}
	return "attachment"
}

func timeFromUnix(ts int64) time.Time {
	if ts <= 0 {
		return time.Now().UTC()
	}
	if ts > 1_000_000_000_000 {
		return time.UnixMilli(ts).UTC()
	}
	return time.Unix(ts, 0).UTC()
}

func firstNonZero(values ...int64) int64 {
	for _, v := range values {
		if v > 0 {
			return v
		}
	}
	return 0
}

// IdempotencyKey returns a deduplication key for a canonical Instagram event.
func IdempotencyKey(ev sharedevents.CanonicalEvent) string {
	if ev.Metadata != nil && ev.Metadata["platform"] == platformInstagram {
		if mid := strings.TrimSpace(ev.Metadata["mid"]); mid != "" {
			return fmt.Sprintf("meta:ig:message:%s", mid)
		}
	}
	if mid := strings.TrimSpace(ev.Metadata["wamid"]); mid != "" {
		return fmt.Sprintf("meta:ig:message:%s", mid)
	}
	return fmt.Sprintf("meta:ig:unknown:%s", ev.EventID)
}

// DLQCategory maps event type to DLQ category.
func DLQCategory(eventType string) string {
	switch eventType {
	case sharedevents.TypeMessageReceived:
		return "message"
	default:
		return "unknown"
	}
}
