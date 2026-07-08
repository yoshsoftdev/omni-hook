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

type metaWebhookPayload struct {
	Object string `json:"object"`
	Entry  []struct {
		ID      string `json:"id"`
		Changes []struct {
			Field string          `json:"field"`
			Value json.RawMessage `json:"value"`
		} `json:"changes"`
	} `json:"entry"`
}

// Normalize converts a Meta WhatsApp webhook body into canonical events.
func Normalize(body []byte) ([]sharedevents.CanonicalEvent, error) {
	var payload metaWebhookPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("parse meta webhook: %w", err)
	}

	var out []sharedevents.CanonicalEvent
	for _, entry := range payload.Entry {
		wabaID := entry.ID
		for _, change := range entry.Changes {
			events, err := normalizeChange(wabaID, change.Field, change.Value)
			if err != nil {
				return nil, err
			}
			out = append(out, events...)
		}
	}
	return out, nil
}

func normalizeChange(wabaID, field string, raw json.RawMessage) ([]sharedevents.CanonicalEvent, error) {
	switch field {
	case "messages":
		received, err := parseInboundMessages(wabaID, raw)
		if err != nil {
			return nil, err
		}
		statuses, err := parseMessageStatuses(raw)
		if err != nil {
			return nil, err
		}
		return append(received, statuses...), nil
	case "message_status", "statuses":
		return parseMessageStatuses(raw)
	case "message_template_status_update":
		return parseTemplateStatus(wabaID, raw)
	case "account_update", "phone_number_name_update", "phone_number_quality_update",
		"smb_app_state_sync", "history", "smb_message_echoes":
		return []sharedevents.CanonicalEvent{buildChannelEvent(field, wabaID, raw)}, nil
	default:
		return []sharedevents.CanonicalEvent{buildChannelEvent(field, wabaID, raw)}, nil
	}
}

func buildChannelEvent(field, wabaID string, raw json.RawMessage) sharedevents.CanonicalEvent {
	phoneNumberID := extractPhoneNumberID(raw)
	payload, _ := json.Marshal(channelPayload{
		Field:         field,
		WABAID:        wabaID,
		PhoneNumberID: phoneNumberID,
		Raw:           raw,
	})
	return sharedevents.CanonicalEvent{
		EventID:    uuid.NewString(),
		Provider:   sharedevents.ProviderMeta,
		Type:       sharedevents.TypeChannelUpdated,
		OccurredAt: time.Now().UTC(),
		Payload:    payload,
		Metadata: map[string]string{
			"waba_id":         wabaID,
			"phone_number_id": phoneNumberID,
			"field":           field,
		},
	}
}

type messagePayload struct {
	WABAID          string          `json:"waba_id"`
	PhoneNumberID   string          `json:"phone_number_id"`
	WAMID           string          `json:"wamid"`
	ReplyToWAMID    string          `json:"reply_to_wamid,omitempty"`
	MessageType     string          `json:"message_type"`
	From            string          `json:"from"`
	ContactWAID     string          `json:"contact_wa_id,omitempty"`
	ContactName     string          `json:"contact_name,omitempty"`
	Timestamp       string          `json:"timestamp,omitempty"`
	DisplayPhone    string          `json:"display_phone_number,omitempty"`
	Raw             json.RawMessage `json:"raw"`
}

type statusPayload struct {
	PhoneNumberID string          `json:"phone_number_id"`
	WAMID         string          `json:"wamid"`
	Status        string          `json:"status"`
	RecipientID   string          `json:"recipient_id,omitempty"`
	Timestamp     string          `json:"timestamp,omitempty"`
	Raw           json.RawMessage `json:"raw"`
}

type templatePayload struct {
	WABAID       string          `json:"waba_id"`
	TemplateID   string          `json:"template_id"`
	TemplateName string          `json:"template_name"`
	Language     string          `json:"language"`
	Event        string          `json:"event"`
	Reason       string          `json:"reason,omitempty"`
	Raw          json.RawMessage `json:"raw"`
}

type channelPayload struct {
	Field         string          `json:"field"`
	WABAID        string          `json:"waba_id"`
	PhoneNumberID string          `json:"phone_number_id"`
	Raw           json.RawMessage `json:"raw"`
}

func parseInboundMessages(wabaID string, raw json.RawMessage) ([]sharedevents.CanonicalEvent, error) {
	var value struct {
		Metadata struct {
			DisplayPhoneNumber string `json:"display_phone_number"`
			PhoneNumberID      string `json:"phone_number_id"`
		} `json:"metadata"`
		Contacts []struct {
			Profile struct {
				Name string `json:"name"`
			} `json:"profile"`
			WAID string `json:"wa_id"`
		} `json:"contacts"`
		Messages []json.RawMessage `json:"messages"`
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}

	contactName, contactWAID := "", ""
	if len(value.Contacts) > 0 {
		contactName = value.Contacts[0].Profile.Name
		contactWAID = value.Contacts[0].WAID
	}

	out := make([]sharedevents.CanonicalEvent, 0, len(value.Messages))
	for _, msgRaw := range value.Messages {
		var msg struct {
			From      string `json:"from"`
			ID        string `json:"id"`
			Type      string `json:"type"`
			Timestamp string `json:"timestamp"`
			Context   struct {
				ID        string `json:"id"`
				MessageID string `json:"message_id"`
			} `json:"context"`
		}
		if err := json.Unmarshal(msgRaw, &msg); err != nil {
			continue
		}
		if msg.ID == "" {
			continue
		}
		waID := contactWAID
		if waID == "" {
			waID = msg.From
		}
		occurredAt := parseTimestamp(msg.Timestamp)
		replyTo := strings.TrimSpace(msg.Context.MessageID)
		if replyTo == "" {
			replyTo = strings.TrimSpace(msg.Context.ID)
		}
		payload, _ := json.Marshal(messagePayload{
			WABAID:        wabaID,
			PhoneNumberID: value.Metadata.PhoneNumberID,
			WAMID:         msg.ID,
			ReplyToWAMID:  replyTo,
			MessageType:   msg.Type,
			From:          msg.From,
			ContactWAID:   waID,
			ContactName:   contactName,
			Timestamp:     msg.Timestamp,
			DisplayPhone:  value.Metadata.DisplayPhoneNumber,
			Raw:           msgRaw,
		})
		out = append(out, sharedevents.CanonicalEvent{
			EventID:    uuid.NewString(),
			Provider:   sharedevents.ProviderMeta,
			Type:       sharedevents.TypeMessageReceived,
			OccurredAt: occurredAt,
			Payload:    payload,
			Metadata: map[string]string{
				"waba_id":         wabaID,
				"phone_number_id": value.Metadata.PhoneNumberID,
				"wamid":           msg.ID,
				"message_type":    msg.Type,
			},
		})
	}
	return out, nil
}

func parseMessageStatuses(raw json.RawMessage) ([]sharedevents.CanonicalEvent, error) {
	var value struct {
		Metadata struct {
			PhoneNumberID string `json:"phone_number_id"`
		} `json:"metadata"`
		Statuses []struct {
			ID          string `json:"id"`
			Status      string `json:"status"`
			Timestamp   string `json:"timestamp"`
			RecipientID string `json:"recipient_id"`
		} `json:"statuses"`
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}

	out := make([]sharedevents.CanonicalEvent, 0, len(value.Statuses))
	for _, st := range value.Statuses {
		eventType := statusEventType(st.Status)
		if eventType == "" {
			continue
		}
		payload, _ := json.Marshal(statusPayload{
			PhoneNumberID: value.Metadata.PhoneNumberID,
			WAMID:         st.ID,
			Status:        st.Status,
			RecipientID:   st.RecipientID,
			Timestamp:     st.Timestamp,
			Raw:           raw,
		})
		out = append(out, sharedevents.CanonicalEvent{
			EventID:    uuid.NewString(),
			Provider:   sharedevents.ProviderMeta,
			Type:       eventType,
			OccurredAt: parseTimestamp(st.Timestamp),
			Payload:    payload,
			Metadata: map[string]string{
				"phone_number_id": value.Metadata.PhoneNumberID,
				"wamid":           st.ID,
				"status":          st.Status,
			},
		})
	}
	return out, nil
}

func parseTemplateStatus(wabaID string, raw json.RawMessage) ([]sharedevents.CanonicalEvent, error) {
	var value struct {
		MessageTemplateID   string `json:"message_template_id"`
		MessageTemplateName string `json:"message_template_name"`
		MessageTemplateLang string `json:"message_template_language"`
		Event               string `json:"event"`
		Reason              string `json:"reason"`
		Timestamp           string `json:"timestamp"`
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	payload, _ := json.Marshal(templatePayload{
		WABAID:       wabaID,
		TemplateID:   value.MessageTemplateID,
		TemplateName: value.MessageTemplateName,
		Language:     value.MessageTemplateLang,
		Event:        value.Event,
		Reason:       value.Reason,
		Raw:          raw,
	})
	ts := parseTimestamp(value.Timestamp)
	return []sharedevents.CanonicalEvent{{
		EventID:    uuid.NewString(),
		Provider:   sharedevents.ProviderMeta,
		Type:       sharedevents.TypeTemplateUpdated,
		OccurredAt: ts,
		Payload:    payload,
		Metadata: map[string]string{
			"waba_id":     wabaID,
			"template_id": value.MessageTemplateID,
		},
	}}, nil
}

func statusEventType(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "sent":
		return sharedevents.TypeMessageStatusSent
	case "delivered":
		return sharedevents.TypeMessageStatusDelivered
	case "read":
		return sharedevents.TypeMessageStatusRead
	case "failed":
		return sharedevents.TypeMessageStatusFailed
	case "deleted":
		return sharedevents.TypeMessageDeleted
	default:
		return ""
	}
}

func extractPhoneNumberID(raw json.RawMessage) string {
	var base struct {
		Metadata struct {
			PhoneNumberID string `json:"phone_number_id"`
		} `json:"metadata"`
	}
	_ = json.Unmarshal(raw, &base)
	return base.Metadata.PhoneNumberID
}

func parseTimestamp(raw string) time.Time {
	if raw == "" {
		return time.Now().UTC()
	}
	if ts, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return time.Unix(ts, 0).UTC()
	}
	return time.Now().UTC()
}

// IdempotencyKey returns a deduplication key for a canonical event.
func IdempotencyKey(ev sharedevents.CanonicalEvent) string {
	switch ev.Type {
	case sharedevents.TypeMessageReceived:
		return fmt.Sprintf("meta:message:%s", ev.Metadata["wamid"])
	case sharedevents.TypeMessageStatusSent, sharedevents.TypeMessageStatusDelivered,
		sharedevents.TypeMessageStatusRead, sharedevents.TypeMessageStatusFailed, sharedevents.TypeMessageDeleted:
		return fmt.Sprintf("meta:status:%s:%s", ev.Metadata["wamid"], ev.Metadata["status"])
	case sharedevents.TypeTemplateUpdated:
		return fmt.Sprintf("meta:template:%s:%d", ev.Metadata["template_id"], ev.OccurredAt.Unix())
	case sharedevents.TypeChannelUpdated:
		return fmt.Sprintf("meta:channel:%s:%s:%d", ev.Metadata["field"], ev.Metadata["phone_number_id"], ev.OccurredAt.Unix())
	default:
		return fmt.Sprintf("meta:unknown:%s", ev.EventID)
	}
}

// DLQCategory maps event type to DLQ category.
func DLQCategory(eventType string) string {
	switch eventType {
	case sharedevents.TypeMessageReceived:
		return "message"
	case sharedevents.TypeMessageStatusSent, sharedevents.TypeMessageStatusDelivered,
		sharedevents.TypeMessageStatusRead, sharedevents.TypeMessageStatusFailed, sharedevents.TypeMessageDeleted:
		return "status"
	case sharedevents.TypeTemplateUpdated:
		return "template"
	case sharedevents.TypeChannelUpdated:
		return "channel"
	default:
		return "unknown"
	}
}
