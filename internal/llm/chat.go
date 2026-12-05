package llm

type Message struct {
	Role    string `json:"role"`    // "system", "user", "assistant"
	Content string `json:"content"` // Prompt text or JSON-encoded agent finding
}

type ChatRequest struct {
	Model          string         `json:"model"` // e.g., "llama3.2" or "mock"
	Messages       []Message      `json:"messages"`
	ResponseFormat map[string]any `json:"response_format"`       // Always false for synchronous triage
	Temperature    float64        `json:"temperature,omitempty"` // 0.0 for deterministic outputs
}

type Choice struct {
	Index        int     `json:"index"`
	Message      Message `json:"message"`
	FinishReason string  `json:"finish_reason"` // "stop"
}

type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type Response struct {
	ID      string   `json:"id"`
	Object  string   `json:"object"` // "chat.completion"
	Created int64    `json:"created"`
	Model   string   `json:"model"`
	Choices []Choice `json:"choices"`
	Usage   Usage    `json:"usage"`
}
