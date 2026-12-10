package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/vartemv/triage-agents/internal/model"
)

func MergeReputationData(jsonPath, csvPath string) error {
	// Read blocklist snapshot
	snapshot, err := readBlocklistSnapshot(jsonPath)
	if err != nil {
		return fmt.Errorf("failed to read blocklist snapshot: %w", err)
	}

	// Read existing CSV
	existingIPs, err := readExistingIPs(csvPath)
	if err != nil {
		return fmt.Errorf("failed to read existing CSV: %w", err)
	}

	// Find new IPs to add
	var newEntries [][]string
	for ip, entry := range snapshot.MaliciousIPs {
		if !existingIPs[ip] {
			newEntries = append(newEntries, []string{
				time.Now().UTC().Format("2006-01-02 15:04:05"),
				ip,
				entry.DstPort,
				"online",
				"",
				entry.Malware,
			})
		}
	}

	if len(newEntries) == 0 {
		fmt.Println("No new IPs to merge")
		return nil
	}

	// Append new entries to CSV
	if err := appendToCSV(csvPath, newEntries); err != nil {
		return fmt.Errorf("failed to append to CSV: %w", err)
	}

	fmt.Printf("Merged %d new IPs into %s\n", len(newEntries), csvPath)
	return nil
}

func readBlocklistSnapshot(path string) (*model.BlocklistSnapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var snapshot model.BlocklistSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return nil, err
	}

	return &snapshot, nil
}

func readExistingIPs(csvPath string) (map[string]bool, error) {
	file, err := os.Open(csvPath)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	reader := csv.NewReader(file)
	reader.Comment = '#'
	reader.LazyQuotes = true

	ipSet := make(map[string]bool)

	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}

		// Skip header row
		if strings.Contains(record[0], "first_seen") {
			continue
		}

		// Extract IP (second column)
		if len(record) >= 2 {
			ipSet[record[1]] = true
		}
	}

	return ipSet, nil
}

func appendToCSV(csvPath string, entries [][]string) error {
	file, err := os.OpenFile(csvPath, os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer file.Close()

	for _, entry := range entries {
		quoted := make([]string, len(entry))
		for i, field := range entry {
			quoted[i] = quoteCSVField(field)
		}
		if _, err := fmt.Fprintln(file, strings.Join(quoted, ",")); err != nil {
			return err
		}
	}

	return nil
}

// quoteCSVField wraps a field in double quotes, matching the source file's
// style, and escapes any embedded quotes by doubling them per RFC 4180.
func quoteCSVField(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}
