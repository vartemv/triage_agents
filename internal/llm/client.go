package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"
)

type LLMClient struct {
	baseURL    string
	model      string
	apiKey     string
	httpClient *http.Client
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
	return &LLMClient{
		baseURL: baseURL,
		model:   model,
		apiKey:  os.Getenv("LLM_API_KEY"),
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

func (lc *LLMClient) QueryModel(ctx context.Context, prompt string, agentName string) (string, error) {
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

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, lc.baseURL+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if lc.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+lc.apiKey)
	}

	req.Header.Set("X-Agent-Role", agentName)

	resp, err := lc.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("llm http request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("llm returned HTTP %d", resp.StatusCode)
	}

	var parsed Response
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", fmt.Errorf("decode llm response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("empty choices from llm")
	}
	return parsed.Choices[0].Message.Content, nil
}
