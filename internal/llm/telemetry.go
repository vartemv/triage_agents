package llm

import "time"

const (
	telemetryPubsubComponentName = "incidentspubsub"
	telemetryLogTopic            = "telemetrylog"
)

type TelemetryEvent struct {
	AgentName        string    `json:"agent_name"`
	IncidentID       string    `json:"incident_id"`
	CallLatencyMs    int64     `json:"call_latency_ms"`
	PromptTokens     int       `json:"prompt_tokens"`
	CompletionTokens int       `json:"completion_tokens"`
	TotalTokens      int       `json:"total_tokens"`
	Timestamp        time.Time `json:"timestamp"`
}
