package metrics

import "testing"

// Alert rules and Grafana dashboards query these exact names (prefixed "omni_").
func TestValuesExposeStableMetricNames(t *testing.T) {
	c := New()
	c.IncRequests()
	c.IncPublishFailures()
	c.IncPublishFailures()
	c.IncDuplicatesSuppressed()
	c.IncEventsPublished(3)
	c.ObserveDuration(10)
	c.ObserveDuration(30)

	got := c.Values()
	want := map[string]int64{
		"webhook_requests_total":              1,
		"webhook_validation_failures_total":   0,
		"webhook_events_published_total":      3,
		"webhook_publish_failures_total":      2,
		"webhook_duplicates_suppressed_total": 1,
		"webhook_dlq_published_total":         0,
		"webhook_processing_duration_ms_avg":  20,
	}
	if len(got) != len(want) {
		t.Fatalf("got %d metrics, want %d: %v", len(got), len(want), got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %d, want %d", k, got[k], v)
		}
	}
}
