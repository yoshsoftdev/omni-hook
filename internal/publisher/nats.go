package publisher

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go"
	sharedconfig "github.com/omnichannel/omni-chan-v2/shared/config"
	sharedevents "github.com/omnichannel/omni-chan-v2/shared/events"
	sharednats "github.com/omnichannel/omni-chan-v2/shared/nats"
	"github.com/omnichannel/omni-chan-v2/shared/observability"
)

type Publisher struct {
	js            nats.JetStreamContext
	cfg           sharedconfig.NATS
	log           *slog.Logger
	internalToken string
}

func New(conn *nats.Conn, cfg sharedconfig.NATS, log *slog.Logger) (*Publisher, error) {
	js, err := conn.JetStream()
	if err != nil {
		return nil, fmt.Errorf("jetstream: %w", err)
	}
	p := &Publisher{js: js, cfg: cfg, log: log, internalToken: cfg.InternalToken}
	if err := p.ensureStream(); err != nil {
		return nil, err
	}
	return p, nil
}

// ensureStream creates or reconciles the shared webhook stream (limits, subjects)
// using the same spec as the backend consumers, so neither side clobbers the other.
func (p *Publisher) ensureStream() error {
	return sharednats.EnsureStream(p.js, sharednats.WebhookStreamSpec(p.cfg), p.log)
}

func (p *Publisher) PublishEvent(ctx context.Context, event sharedevents.CanonicalEvent) error {
	subject := sharedevents.MetaSubject(event.Type)
	return p.publish(ctx, subject, event)
}

type DLQMessage struct {
	Category string                       `json:"category"`
	Error    string                       `json:"error"`
	RawBody  json.RawMessage              `json:"raw_body,omitempty"`
	Event    *sharedevents.CanonicalEvent `json:"event,omitempty"`
	At       time.Time                    `json:"at"`
}

func (p *Publisher) PublishDLQ(ctx context.Context, category string, errMsg string, raw []byte, event *sharedevents.CanonicalEvent) error {
	payload, err := json.Marshal(DLQMessage{
		Category: category,
		Error:    errMsg,
		RawBody:  raw,
		Event:    event,
		At:       time.Now().UTC(),
	})
	if err != nil {
		return err
	}
	subject := sharedevents.MetaDLQSubject(category)
	msg := &nats.Msg{Subject: subject, Data: payload, Header: nats.Header{}}
	if p.internalToken != "" {
		msg.Header.Set("X-Internal-Token", p.internalToken)
	}
	_, err = p.js.PublishMsg(msg)
	return err
}

func (p *Publisher) publish(ctx context.Context, subject string, event sharedevents.CanonicalEvent) error {
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	msg := &nats.Msg{Subject: subject, Data: data, Header: nats.Header{}}
	if p.internalToken != "" {
		msg.Header.Set("X-Internal-Token", p.internalToken)
	}
	observability.Inject(ctx, msg.Header)
	if event.EventID != "" {
		// Server-side dedup: a retry of a publish that actually landed is dropped.
		msg.Header.Set(nats.MsgIdHdr, event.EventID)
	}

	retries := p.cfg.MaxPublishRetry
	if retries < 1 {
		retries = 1
	}
	var lastErr error
	for attempt := 1; attempt <= retries; attempt++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		_, lastErr = p.js.PublishMsg(msg)
		if lastErr == nil {
			return nil
		}
		p.log.Warn("nats publish retry", "subject", subject, "attempt", attempt, "error", lastErr)
		time.Sleep(p.cfg.PublishRetryWait * time.Duration(attempt))
	}
	return fmt.Errorf("publish %s: %w", subject, lastErr)
}

func Connect(url string) (*nats.Conn, error) {
	return nats.Connect(url,
		nats.Name("webhook-service"),
		nats.MaxReconnects(-1),
		nats.ReconnectWait(2*time.Second),
	)
}
