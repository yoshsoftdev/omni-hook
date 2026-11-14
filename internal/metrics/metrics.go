package metrics

import "sync/atomic"

// Collector tracks webhook ingestion counters.
type Collector struct {
	requestsTotal           atomic.Int64
	validationFailures      atomic.Int64
	eventsPublished         atomic.Int64
	publishFailures         atomic.Int64
	duplicatesSuppressed    atomic.Int64
	dlqPublished            atomic.Int64
	processingDurationMs    atomic.Int64
	processingDurationCount atomic.Int64
}

func New() *Collector {
	return &Collector{}
}

func (c *Collector) IncRequests()               { c.requestsTotal.Add(1) }
func (c *Collector) IncValidationFailures()     { c.validationFailures.Add(1) }
func (c *Collector) IncEventsPublished(n int64) { c.eventsPublished.Add(n) }
func (c *Collector) IncPublishFailures()        { c.publishFailures.Add(1) }
func (c *Collector) IncDuplicatesSuppressed()   { c.duplicatesSuppressed.Add(1) }
func (c *Collector) IncDLQPublished()           { c.dlqPublished.Add(1) }

func (c *Collector) ObserveDuration(ms int64) {
	c.processingDurationMs.Add(ms)
	c.processingDurationCount.Add(1)
}

type Snapshot struct {
	WebhookRequestsTotal           int64 `json:"webhook_requests_total"`
	WebhookValidationFailuresTotal int64 `json:"webhook_validation_failures_total"`
	WebhookEventsPublishedTotal    int64 `json:"webhook_events_published_total"`
	WebhookPublishFailuresTotal    int64 `json:"webhook_publish_failures_total"`
	WebhookDuplicatesSuppressed    int64 `json:"webhook_duplicates_suppressed_total"`
	WebhookDLQPublishedTotal       int64 `json:"webhook_dlq_published_total"`
	WebhookProcessingDurationMs    int64 `json:"webhook_processing_duration_ms_avg"`
}

func (c *Collector) Snapshot() Snapshot {
	count := c.processingDurationCount.Load()
	avg := int64(0)
	if count > 0 {
		avg = c.processingDurationMs.Load() / count
	}
	return Snapshot{
		WebhookRequestsTotal:           c.requestsTotal.Load(),
		WebhookValidationFailuresTotal: c.validationFailures.Load(),
		WebhookEventsPublishedTotal:    c.eventsPublished.Load(),
		WebhookPublishFailuresTotal:    c.publishFailures.Load(),
		WebhookDuplicatesSuppressed:    c.duplicatesSuppressed.Load(),
		WebhookDLQPublishedTotal:       c.dlqPublished.Load(),
		WebhookProcessingDurationMs:    avg,
	}
}

// Values returns the snapshot keyed by its exported metric names (for Prometheus).
func (c *Collector) Values() map[string]int64 {
	s := c.Snapshot()
	return map[string]int64{
		"webhook_requests_total":              s.WebhookRequestsTotal,
		"webhook_validation_failures_total":   s.WebhookValidationFailuresTotal,
		"webhook_events_published_total":      s.WebhookEventsPublishedTotal,
		"webhook_publish_failures_total":      s.WebhookPublishFailuresTotal,
		"webhook_duplicates_suppressed_total": s.WebhookDuplicatesSuppressed,
		"webhook_dlq_published_total":         s.WebhookDLQPublishedTotal,
		"webhook_processing_duration_ms_avg":  s.WebhookProcessingDurationMs,
	}
}
