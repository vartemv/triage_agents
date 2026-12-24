package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/vartemv/triage-agents/internal/model"
)

func isExternalIP(s string) bool {
	ip := net.ParseIP(strings.TrimSpace(s))
	return ip != nil && !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsMulticast() && !ip.IsLinkLocalUnicast() && !strings.HasPrefix(s, "147.32.")
}

func main() {
	if len(os.Args) < 2 {
		fmt.Println("Usage: go run slicer.go <path/to/capture.binetflow>")
		os.Exit(1)
	}

	f, err := os.Open(os.Args[1])
	if err != nil {
		panic(err)
	}
	defer f.Close()

	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		panic(err)
	}

	// Partition cleaned rows (Label stripped) by target class
	buckets := map[string][][]string{
		"malicious":  {},
		"suspicious": {},
		"benign":     {},
	}

	for i, row := range rows {
		if i == 0 {
			continue
		}
		proto := strings.ToLower(strings.TrimSpace(row[2]))
		if proto == "arp" || proto == "llc" || proto == "igmp" || proto == "ipv6-icmp" {
			continue
		}
		src, dst, state := strings.TrimSpace(row[3]), strings.TrimSpace(row[6]), strings.TrimSpace(row[8])
		label := ""
		if len(row) >= 15 {
			label = strings.TrimSpace(row[len(row)-1])
		}

		// Strip trailing Label / payload columns (keep first 14 flow fields)
		clean := make([]string, 14)
		for j := 0; j < 14; j++ {
			clean[j] = strings.TrimSpace(row[j])
		}

		switch {
		case strings.Contains(label, "From-Botnet"):
			buckets["malicious"] = append(buckets["malicious"], clean)
		case (src == "147.32.84.171" || dst == "147.32.84.165") && (state == "S_" || state == "S_RA" || state == "INT" || state == "URP" || state == "URH"):
			buckets["suspicious"] = append(buckets["suspicious"], clean)
		case strings.Contains(label, "From-Normal") || src == "147.32.86.20" || src == "147.32.84.138":
			buckets["benign"] = append(buckets["benign"], clean)
		}
	}

	_ = os.MkdirAll("bundles/incidents", 0o755)
	_ = os.MkdirAll("bundles/reputation", 0o755)

	snapshot := model.BlocklistSnapshot{
		SnapshotDate:     "2026-12-01",
		MaliciousIPs:     map[string]model.BlocklistEntry{},
		MaliciousDomains: map[string]model.BlocklistEntry{},
	}

	plan := []struct {
		label    string
		scenario string
		ruleID   string
		count    int
		winSize  int
	}{
		{"malicious", "c2_and_port_scan", "SIEM-4471", 10, 40},
		{"suspicious", "anomalous_probing", "SIEM-2890", 5, 30},
		{"benign", "benign_lookalike", "SIEM-1133", 10, 40},
	}

	id := 1
	for _, p := range plan {
		rows := buckets[p.label]
		for b := 0; b < p.count; b++ {
			start := b * p.winSize
			if start+5 >= len(rows) {
				break
			}
			end := start + p.winSize
			if end > len(rows) {
				end = len(rows)
			}

			var telemetry []string
			ipPortMap := map[string]string{}
			var firstSrc, firstDst, firstPort, firstTS string

			for _, r := range rows[start:end] {
				telemetry = append(telemetry, strings.Join(r, ","))
				if isExternalIP(r[6]) {
					if _, exists := ipPortMap[r[6]]; !exists {
						ipPortMap[r[6]] = r[7]
					}
					if firstDst == "" {
						firstTS, firstSrc, firstDst, firstPort = r[0], r[3], r[6], r[7]
					}
				} else if isExternalIP(r[3]) {
					if _, exists := ipPortMap[r[3]]; !exists {
						ipPortMap[r[3]] = r[4]
					}
					if firstDst == "" {
						firstTS, firstSrc, firstDst, firstPort = r[0], r[6], r[3], r[4]
					}
				}
			}

			var extIPs []string
			for ip, port := range ipPortMap {
				extIPs = append(extIPs, ip)
				// Seed only malicious external endpoints into blocklist snapshot
				if p.label == "malicious" {
					snapshot.MaliciousIPs[ip] = model.BlocklistEntry{
						Feed:       "ctu13-feodo-seed",
						Malware:    "Neris",
						Confidence: "high",
						DstPort:    port,
					}
				}
			}

			bundle := model.FullIncident{
				Scenario:      p.scenario,
				Indicators:    model.Indicators{IPs: extIPs, Domains: []string{}},
				ExpectedLabel: p.label,
				Info: model.Incident{
					IncidentID: fmt.Sprintf("inc-%02d", id),
					Telemetry:  telemetry,
					Alert: model.Alert{
						Timestamp: firstTS,
						Rule:      fmt.Sprintf("Automated alert trigger (%s)", p.ruleID),
						SrcIP:     firstSrc,
						DstIP:     firstDst,
						DstPort:   firstPort,
					},
				},
			}

			raw, _ := json.MarshalIndent(bundle, "", "  ")
			_ = os.WriteFile(filepath.Join("bundles/incidents", fmt.Sprintf("inc-%02d.json", id)), raw, 0o644)
			id++
		}
	}

	snapBytes, _ := json.MarshalIndent(snapshot, "", "  ")
	_ = os.WriteFile("bundles/reputation/blocklist_snapshot.json", snapBytes, 0o644)
	fmt.Printf("Generated %d bundles and %d blocklist IPs\n", id-1, len(snapshot.MaliciousIPs))

	err = MergeReputationData("bundles/reputation/blocklist_snapshot.json", "reputation/ipblocklist_aggressive.csv")
	if err != nil {
		fmt.Println(err.Error())
		return
	}
}
