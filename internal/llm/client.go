package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	dapr "github.com/dapr/go-sdk/client"
	"github.com/vartemv/triage-agents/internal/daprutil"
)

type LLMClient struct {
	baseURL    string
	model      string
	apiKey     string
	httpClient *http.Client
	dClient    dapr.Client
}

func NewClient() *LLMClient {
	baseURL := os.Getenv("LLM_BASE_URL")
	if baseURL == "" {
		baseURL = "http://localhost:8080/v1" // default Ollama endpoint
	}
	model := os.Getenv("LLM_MODEL")
	if model == "" {
		model = "llama3.2"
	}
	dClient := daprutil.MustNewClient()
	return &LLMClient{
		baseURL: baseURL,
		model:   model,
		apiKey:  os.Getenv("LLM_API_KEY"),
		httpClient: &http.Client{
			Timeout: 50 * time.Second,
		},
		dClient: dClient,
	}
}

func (lc *LLMClient) publishTelemetry(ctx context.Context, event TelemetryEvent) {
	if lc.dClient == nil {
		return
	}
	if err := lc.dClient.PublishEvent(ctx, telemetryPubsubComponentName, telemetryLogTopic, event); err != nil {
		log.Printf("[llm-client] agent=%s failed to publish telemetry: %v", event.AgentName, err)
	}
}

func (lc *LLMClient) QueryModel(ctx context.Context, prompt string, agentName string, incidentID string) (string, error) {
	reqBody := ChatRequest{
		Model: lc.model,
		Messages: []Message{
			{Role: "user", Content: prompt},
		},
		ResponseFormat: map[string]any{"type": "json_object"},
		Temperature:    0.1,
	}

	raw, err := json.Marshal(reqBody)
	if err != nil {
		return "", err
	}

	url := lc.baseURL + "/chat/completions"
	log.Printf("[llm-client] agent=%s POST %s model=%s promptLen=%d", agentName, url, lc.model, len(prompt))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if lc.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+lc.apiKey)
	}

	req.Header.Set("X-Incident-ID", incidentID)
	req.Header.Set("X-Agent-Role", agentName)

	start := time.Now()
	resp, err := lc.httpClient.Do(req)
	if err != nil {
		log.Printf("[llm-client] agent=%s request failed after %s: %v", agentName, time.Since(start), err)
		return "", fmt.Errorf("llm http request failed: %w", err)
	}
	defer resp.Body.Close()
	latency := time.Since(start)
	log.Printf("[llm-client] agent=%s response status=%d took=%s", agentName, resp.StatusCode, latency)

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read llm response: %w", err)
	}
	log.Printf("[llm-client] agent=%s raw response body: %s", agentName, body)

	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("llm returned HTTP %d: %s", resp.StatusCode, body)
	}

	var parsed Response
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("decode llm response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("empty choices from llm")
	}
	content := parsed.Choices[0].Message.Content
	if content == "" {
		log.Printf("[llm-client] agent=%s WARNING: LLM returned an empty message content", agentName)
	}

	lc.publishTelemetry(ctx, TelemetryEvent{
		AgentName:        agentName,
		IncidentID:       incidentID,
		CallLatencyMs:    latency.Milliseconds(),
		PromptTokens:     parsed.Usage.PromptTokens,
		CompletionTokens: parsed.Usage.CompletionTokens,
		TotalTokens:      parsed.Usage.TotalTokens,
		Timestamp:        time.Now(),
	})

	return content, nil
}
