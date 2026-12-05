package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"

	"github.com/vartemv/triage-agents/internal/model"
)

type ThreatIntelAgent struct {
	Name       string
	Filesystem fs.FS
	SourcePath string
}

func NewThreatIntelAgent(name string, filesystem fs.FS, sourcePath string) *ThreatIntelAgent {
	return &ThreatIntelAgent{
		Name:       name,
		Filesystem: filesystem,
		SourcePath: sourcePath,
	}
}

type IndicatorMatch struct {
	Indicator  string                 `json:"indicator"`
	Found      bool                   `json:"found"`
	Entry      *model.BlocklistEntry  `json:"entry,omitempty"`
	Confidence string                 `json:"confidence"`
}

type ThreatIntelReport struct {
	Matches      []IndicatorMatch `json:"matches"`
	ThreatScore  int              `json:"threat_score"`
	Summary      string           `json:"summary"`
}

func (tia *ThreatIntelAgent) Analyze(ctx context.Context, incident model.Incident) (model.Report, error) {
	select {
	case <-ctx.Done():
		return model.Report{Summary: "Timeout"}, errors.New("context done, didn't get blocklist data")
	default:
		// Load blocklist snapshot
		snapshot, err := tia.loadBlocklistSnapshot()
		if err != nil {
			return model.Report{Summary: "Failed to load blocklist"}, err
		}

		// Extract indicators from incident
		indicators := tia.extractIndicators(incident)

		// Check indicators against blocklist
		matches := tia.checkIndicators(snapshot, indicators)

		// Build report
		report := tia.buildReport(matches)

		// Convert to JSON for the report summary
		reportJSON, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return model.Report{Summary: "Failed to serialize report"}, err
		}

		return model.Report{Summary: string(reportJSON)}, nil
	}
}

func (tia *ThreatIntelAgent) loadBlocklistSnapshot() (*model.BlocklistSnapshot, error) {
	data, err := fs.ReadFile(tia.Filesystem, tia.SourcePath)
	if err != nil {
		return nil, err
	}

	var snapshot model.BlocklistSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return nil, err
	}

	return &snapshot, nil
}

func (tia *ThreatIntelAgent) extractIndicators(incident model.Incident) model.Indicators {
	// Parse incident to get external IPs
	parsed := model.ParseIncident(incident)

	return model.Indicators{
		IPs:     parsed.ExternalIPs,
		Domains: []string{}, // Currently no domain extraction
	}
}

func (tia *ThreatIntelAgent) checkIndicators(snapshot *model.BlocklistSnapshot, indicators model.Indicators) []IndicatorMatch {
	var matches []IndicatorMatch

	// Check IPs
	for _, ip := range indicators.IPs {
		if entry, found := snapshot.MaliciousIPs[ip]; found {
			matches = append(matches, IndicatorMatch{
				Indicator:  ip,
				Found:      true,
				Entry:      &entry,
				Confidence: entry.Confidence,
			})
		} else {
			matches = append(matches, IndicatorMatch{
				Indicator:  ip,
				Found:      false,
				Confidence: "none",
			})
		}
	}

	// Check Domains
	for _, domain := range indicators.Domains {
		if entry, found := snapshot.MaliciousDomains[domain]; found {
			matches = append(matches, IndicatorMatch{
				Indicator:  domain,
				Found:      true,
				Entry:      &entry,
				Confidence: entry.Confidence,
			})
		} else {
			matches = append(matches, IndicatorMatch{
				Indicator:  domain,
				Found:      false,
				Confidence: "none",
			})
		}
	}

	return matches
}

func (tia *ThreatIntelAgent) buildReport(matches []IndicatorMatch) ThreatIntelReport {
	threatScore := 0
	foundCount := 0

	for _, match := range matches {
		if match.Found {
			foundCount++
			switch match.Confidence {
			case "high":
				threatScore += 100
			case "medium":
				threatScore += 50
			case "low":
				threatScore += 25
			}
		}
	}

	summary := fmt.Sprintf("Found %d/%d indicators in blocklist. Threat score: %d",
		foundCount, len(matches), threatScore)

	return ThreatIntelReport{
		Matches:     matches,
		ThreatScore: threatScore,
		Summary:     summary,
	}
}
