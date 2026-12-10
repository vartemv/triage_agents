package model

type BlocklistEntry struct {
	Feed       string `json:"feed"`
	Malware    string `json:"malware"`
	Confidence string `json:"confidence"`
	DstPort    string `json:"dst_port"`
}

type BlocklistSnapshot struct {
	SnapshotDate     string                    `json:"snapshot_date"`
	MaliciousIPs     map[string]BlocklistEntry `json:"malicious_ips"`
	MaliciousDomains map[string]BlocklistEntry `json:"malicious_domains"`
}
