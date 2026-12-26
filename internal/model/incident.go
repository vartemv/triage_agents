package model

import (
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	pb "github.com/vartemv/triage-agents/internal/grpc"
)

type Alert struct {
	Timestamp string `json:"timestamp"`
	Rule      string `json:"rule"`
	SrcIP     string `json:"src_ip"`
	DstIP     string `json:"dst_ip"`
	DstPort   string `json:"dst_port"`
}

type Indicators struct {
	IPs     []string `json:"ips"`
	Domains []string `json:"domains"`
}

type FullIncident struct {
	Scenario      string     `json:"scenario"`
	Indicators    Indicators `json:"indicators"`
	ExpectedLabel string     `json:"expected_label"`
	Info          Incident   `json:"incident"`
}

type Incident struct {
	IncidentID string   `json:"incident_id"`
	Alert      Alert    `json:"alert"`
	Telemetry  []string `json:"telemetry"`
}

// BuildLoadBatch produces a batch of `count` incidents for the Load
// experiment by cycling through `base` (the real fixtures) and reassigning
// IDs under a dedicated "inc-load-NNNN" namespace, so the batch size is
// decoupled from the fixed 25-incident dataset and never collides with IDs
// used by the other experiments. If count <= 0, base is returned unchanged.
func BuildLoadBatch(base []Incident, count int) []Incident {
	if count <= 0 || len(base) == 0 {
		return base
	}
	batch := make([]Incident, count)
	for i := 0; i < count; i++ {
		inc := base[i%len(base)]
		inc.IncidentID = fmt.Sprintf("inc-load-%04d", i+1)
		batch[i] = inc
	}
	return batch
}

type ParsedIncident struct {
	Incident            Incident       `json:"incident"`
	TotalFlows          int            `json:"total_flows"`
	ExternalIPs         []string       `json:"external_ips"`
	UniqueDstIPs        int            `json:"unique_dst_ips"`
	UniqueDstPorts      int            `json:"unique_dst_ports"`
	FailedProbes        int            `json:"failed_probes"`
	EstablishedFlows    int            `json:"established_flows"`
	StateCounts         map[string]int `json:"state_counts"`
	ObservedPorts       []int          `json:"observed_ports"`
	MaxDurationSec      float64        `json:"max_duration_sec"`
	HasDNSContext       bool           `json:"has_dns_context"`
	MeanInterArrivalSec float64        `json:"mean_inter_arrival_sec"`
}

type Report struct {
	Summary string `json:"summary"`
}

// ExtractDecision pulls the final verdict out of a raw LLM response string.
// critic-agent's and single-agent's responses are {"decision": "...", "reasoning": "..."};
// evidence-agent's intermediate response instead uses {"suggestion": "...", "reasoning": "..."}.
// Returns "" if the summary isn't valid JSON or carries neither key.
func ExtractDecision(summary string) string {
	var parsed struct {
		Decision   string `json:"decision"`
		Suggestion string `json:"suggestion"`
	}
	if err := json.Unmarshal([]byte(summary), &parsed); err != nil {
		return ""
	}
	if parsed.Decision != "" {
		return parsed.Decision
	}
	return parsed.Suggestion
}

type FindingEvent struct {
	Incident  Incident `json:"incident"`
	AgentName string   `json:"agentName"`
	Report    Report
}

type ExpectedSet struct {
	Incident Incident `json:"incident"`
	Set      []string
}

// AuditInputEvent and AuditOutputEvent are separate append-only audit-trail
// entries for one agent invocation - published to a dedicated pub/sub topic,
// which Dapr's Redis pub/sub backs with a Redis Stream (XAdd): an immutable,
// ordered log that persists whether or not anything ever subscribes to it.
type AuditInputEvent struct {
	AgentName   string    `json:"agent_name"`
	Incident    Incident  `json:"incident"`
	ExpectedSet []string  `json:"expected_set,omitempty"`
	Timestamp   time.Time `json:"timestamp"`
}

type AuditOutputEvent struct {
	AgentName  string    `json:"agent_name"`
	IncidentID string    `json:"incident_id"`
	Report     Report    `json:"report"`
	Timestamp  time.Time `json:"timestamp"`
}

// IncidentQueuedEvent marks the moment an incident is first handed off to the
// pipeline (published to the "incidents" topic, or scheduled as a workflow
// instance) - the anchor for measuring true end-to-end latency, paired
// against critic-agent's AuditOutputEvent for the same incident.
type IncidentQueuedEvent struct {
	IncidentID string    `json:"incident_id"`
	Timestamp  time.Time `json:"timestamp"`
}

// IncidentCompletedEvent marks the moment critic-agent produces the final
// decision for an incident - the closing bookend for end-to-end latency,
// paired against IncidentQueuedEvent for the same incident.
type IncidentCompletedEvent struct {
	IncidentID string    `json:"incident_id"`
	Decision   string    `json:"decision,omitempty"`
	Timestamp  time.Time `json:"timestamp"`
}

func ParseIncident(inc Incident) ParsedIncident {
	res := ParsedIncident{
		StateCounts: make(map[string]int),
	}
	res.Incident = inc
	extIPs := make(map[string]bool)
	dstIPs := make(map[string]bool)
	dstPorts := make(map[int]bool)
	var timestamps []time.Time

	for _, line := range inc.Telemetry {
		cols := strings.Split(line, ",")
		if len(cols) < 14 {
			continue
		}
		res.TotalFlows++

		if ts, err := time.Parse("2006/01/02 15:04:05.000000", strings.TrimSpace(cols[0])); err == nil {
			timestamps = append(timestamps, ts)
		}
		if dur, err := strconv.ParseFloat(strings.TrimSpace(cols[1]), 64); err == nil && dur > res.MaxDurationSec {
			res.MaxDurationSec = dur
		}

		src := strings.TrimSpace(cols[3])
		dst := strings.TrimSpace(cols[6])
		dport, _ := strconv.Atoi(strings.TrimSpace(cols[7]))
		state := strings.TrimSpace(cols[8])

		res.StateCounts[state]++
		dstIPs[dst] = true
		if dport > 0 {
			dstPorts[dport] = true
			if dport == 53 {
				res.HasDNSContext = true
			}
		}

		if isRoutableExternal(dst) {
			extIPs[dst] = true
		}
		if isRoutableExternal(src) {
			extIPs[src] = true
		}

		switch state {
		case "S_", "S_RA", "INT", "URP", "URH":
			res.FailedProbes++
		default:
			if strings.Contains(state, "PA") || state == "CON" {
				res.EstablishedFlows++
			}
		}
	}

	for ip := range extIPs {
		res.ExternalIPs = append(res.ExternalIPs, ip)
	}
	for p := range dstPorts {
		res.ObservedPorts = append(res.ObservedPorts, p)
	}
	res.UniqueDstIPs = len(dstIPs)
	res.UniqueDstPorts = len(dstPorts)

	if len(timestamps) > 1 {
		var totalDelta float64
		for i := 1; i < len(timestamps); i++ {
			d := timestamps[i].Sub(timestamps[i-1]).Seconds()
			if d >= 0 {
				totalDelta += d
			}
		}
		res.MeanInterArrivalSec = totalDelta / float64(len(timestamps)-1)
	}
	return res
}

func isRoutableExternal(ipStr string) bool {
	ip := net.ParseIP(ipStr)
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
		return false
	}
	return !strings.HasPrefix(ipStr, "147.32.") // exclude local CTU lab subnet
}

func ToPBIncident(inc Incident) pb.Incident {
	return pb.Incident{
		IncidentId: inc.IncidentID,
		Alert: &pb.Alert{
			Timestamp: inc.Alert.Timestamp,
			Rule:      inc.Alert.Rule,
			SrcIp:     inc.Alert.SrcIP,
			DstIp:     inc.Alert.DstIP,
			DstPort:   inc.Alert.DstPort,
		},
		Telemetry: inc.Telemetry,
	}
}
