package model

import (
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
