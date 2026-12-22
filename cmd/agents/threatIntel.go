package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"

	"github.com/vartemv/triage-agents/internal/model"
)

type ThreatIntelAgent struct {
	Name     string
	Snapshot *model.BlocklistSnapshot
}

func NewThreatIntelAgent(name string, snapshot *model.BlocklistSnapshot) *ThreatIntelAgent {
	return &ThreatIntelAgent{
		Name:     name,
		Snapshot: snapshot,
	}
}

type IndicatorMatch struct {
	Indicator  string                `json:"indicator"`
	Found      bool                  `json:"found"`
	Entry      *model.BlocklistEntry `json:"entry,omitempty"`
	Confidence string                `json:"confidence"`
}

type ThreatIntelReport struct {
	Matches     []IndicatorMatch `json:"matches"`
	ThreatScore int              `json:"threat_score"`
	Summary     string           `json:"summary"`
}

func (tia *ThreatIntelAgent) Analyze(ctx context.Context, incident model.Incident) (model.Report, error) {
	select {
	case <-ctx.Done():
		log.Printf("[%s] Analyze incident=%s aborted: context done before starting", tia.Name, incident.IncidentID)
		return model.Report{Summary: "Timeout"}, errors.New("context done, didn't get blocklist data")
	default:
		log.Printf("[%s] Analyze incident=%s input=%+v", tia.Name, incident.IncidentID, incident)

		// Extract indicators from incident
		indicators := tia.extractIndicators(incident)
		log.Printf("[%s] incident=%s extracted indicators=%+v", tia.Name, incident.IncidentID, indicators)

		// Check indicators against blocklist
		matches := tia.checkIndicators(tia.Snapshot, indicators)
		log.Printf("[%s] incident=%s blocklist matches=%+v", tia.Name, incident.IncidentID, matches)

		// Build report
		report := tia.buildReport(matches)
		log.Printf("[%s] incident=%s built report=%+v", tia.Name, incident.IncidentID, report)

		// Convert to JSON for the report summary
		reportJSON, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			log.Printf("[%s] incident=%s failed to serialize report: %v", tia.Name, incident.IncidentID, err)
			return model.Report{Summary: "Failed to serialize report"}, err
		}

		return model.Report{Summary: string(reportJSON)}, nil
	}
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
