package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

type FaultConfig struct {
	LatencyMs int     `json:"latency_ms"`
	JitterMs  int     `json:"jitter_ms"`
	ErrorRate float64 `json:"error_rate"` // 0.0 to 1.0
	FailMode  string  `json:"fail_mode"`  // http_500, http_503, http_429, timeout, drop, corrupt_json
	FailNextN int     `json:"fail_next_n"`
}

type Stats struct {
	TotalRequests  uint64            `json:"total_requests"`
	Succeeded      uint64            `json:"succeeded"`
	FailedInjected uint64            `json:"failed_injected"`
	CallsByKey     map[string]uint64 `json:"calls_by_key"`
}

var (
	cfgMu     sync.RWMutex
	cfg       = FaultConfig{LatencyMs: 5000, FailMode: "http_503"}
	fixtures  = map[string]string{}
	statsMu   sync.Mutex
	callsByID = map[string]uint64{}
	totalReqs atomic.Uint64
	okReqs    atomic.Uint64
	failReqs  atomic.Uint64

	//go:embed index.html
	dashboardHTML []byte
)

func main() {
	loadFixtures(os.Getenv("FIXTURES_PATH"))

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/chat/completions", handleChat)
	mux.HandleFunc("POST /admin/config", handleSetConfig)
	mux.HandleFunc("GET /admin/stats", handleGetStats)
	mux.HandleFunc("POST /admin/reset", handleResetStats)
	mux.HandleFunc("GET /admin/fixtures", handleGetFixtures)
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(dashboardHTML)
	})

	log.Println("mockllm listening on :8080")
	log.Fatal(http.ListenAndServe(":8080", mux))
}

func loadFixtures(path string) {
	// Fallback defaults so the mock works immediately without a file.
	// Keys must match the agentName constants the agents actually send via
	// X-Agent-Role (evidence-agent, threat-intel, critic-agent), not shortened names.
	fixtures["default:evidence-agent"] = `{"summary":"Periodic outbound HTTPS beacons every 60s","indicators":["198.51.100.42"]}`
	fixtures["default:threatintel-agent"] = `{"matched_indicators":["198.51.100.42"],"risk":"high"}`
	fixtures["default:critic-agent"] = `{"decision":"malicious","confidence":0.94,"reason":"C2 beacon pattern matched blocklist"}`
	fixtures["default:single"] = `{"decision":"malicious","confidence":0.91,"reason":"Periodic C2 traffic to known bad IP"}`

	if path == "" {
		return
	}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &fixtures)
	}
}

func handleChat(w http.ResponseWriter, r *http.Request) {
	totalReqs.Add(1)

	incID := r.Header.Get("X-Incident-ID")
	role := r.Header.Get("X-Agent-Role")
	if role == "" {
		role = "single"
	}
	key := fmt.Sprintf("%s:%s", incID, role)

	statsMu.Lock()
	callsByID[key]++
	statsMu.Unlock()

	cfgMu.Lock()
	cur := cfg
	forcedFail := false
	if cur.FailNextN > 0 {
		cfg.FailNextN--
		forcedFail = true
	}
	cfgMu.Unlock()

	if override := r.Header.Get("X-Mock-Fail-Mode"); override != "" {
		cur.FailMode = override
		forcedFail = true
	}

	// Simulate base processing latency + jitter
	delay := cur.LatencyMs
	if cur.JitterMs > 0 {
		delay += rand.IntN(cur.JitterMs)
	}
	if delay > 0 {
		time.Sleep(time.Duration(delay) * time.Millisecond)
	}

	// Decide whether to inject a failure
	if forcedFail || (cur.ErrorRate > 0 && rand.Float64() < cur.ErrorRate) {
		failReqs.Add(1)
		injectFailure(w, cur.FailMode)
		return
	}

	// Lookup deterministic fixture
	content, ok := fixtures[key]
	if !ok {
		content, ok = fixtures["default:"+role]
	}
	if !ok {
		log.Printf("[llm-mock] WARNING: no fixture for key=%q or default:%s, returning empty content", key, role)
	} else {
		log.Printf("[llm-mock] role=%s incident=%s resolved content=%s", role, incID, content)
	}

	okReqs.Add(1)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id":      "mock-" + incID + "-" + role,
		"object":  "chat.completion",
		"created": time.Now().Unix(),
		"model":   "mock-llm",
		"choices": []map[string]any{
			{"index": 0, "message": map[string]string{"role": "assistant", "content": content}, "finish_reason": "stop"},
		},
		"usage": map[string]int{"prompt_tokens": 250, "completion_tokens": 45, "total_tokens": 295},
	})
}

func injectFailure(w http.ResponseWriter, mode string) {
	switch mode {
	case "http_500":
		http.Error(w, `{"error":"internal server error"}`, http.StatusInternalServerError)
	case "http_429":
		w.Header().Set("Retry-After", "1")
		http.Error(w, `{"error":"rate limit exceeded"}`, http.StatusTooManyRequests)
	case "timeout":
		time.Sleep(30 * time.Second)
		http.Error(w, `{"error":"gateway timeout"}`, http.StatusGatewayTimeout)
	case "drop":
		if hj, ok := w.(http.Hijacker); ok {
			if conn, _, err := hj.Hijack(); err == nil {
				_ = conn.Close()
			}
		}
	case "corrupt_json":
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`\{"id":"broken","choices":\[\{"message":\{"content":"\{\"truncated":`))
	default: // http_503
		http.Error(w, `{"error":"service unavailable"}`, http.StatusServiceUnavailable)
	}
}

func handleSetConfig(w http.ResponseWriter, r *http.Request) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func handleGetStats(w http.ResponseWriter, _ *http.Request) {
	statsMu.Lock()
	copyMap := make(map[string]uint64, len(callsByID))
	for k, v := range callsByID {
		copyMap[k] = v
	}
	statsMu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(Stats{
		TotalRequests:  totalReqs.Load(),
		Succeeded:      okReqs.Load(),
		FailedInjected: failReqs.Load(),
		CallsByKey:     copyMap,
	})
}

func handleGetFixtures(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(fixtures)
}

func handleResetStats(w http.ResponseWriter, _ *http.Request) {
	totalReqs.Store(0)
	okReqs.Store(0)
	failReqs.Store(0)
	statsMu.Lock()
	callsByID = map[string]uint64{}
	statsMu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}
