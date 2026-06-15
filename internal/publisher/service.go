package publisher

import (
	"context"
	"log/slog"

	sharednats "github.com/omnichannel/omni-chan-v2/shared/nats"
)

type Service struct {
	pub *sharednats.Publisher
	log *slog.Logger
}

func New(pub *sharednats.Publisher, log *slog.Logger) *Service {
	return &Service{pub: pub, log: log}
}

func (s *Service) Publish(ctx context.Context, eventType, source string, payload any, metadata map[string]string) error {
	return s.pub.Publish(ctx, eventType, source, payload, metadata)
}
