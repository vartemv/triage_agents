package dataloader

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"io/fs"
	"path"
	"strings"

	"github.com/vartemv/triage-agents/internal/model"
)

type DirJSONLoader struct {
	Filesystem fs.FS
	Dir        string
}

func NewDirJSONLoader(f fs.FS, d string) *DirJSONLoader {
	return &DirJSONLoader{
		Filesystem: f,
		Dir:        d,
	}
}

func (dl *DirJSONLoader) Load(ctx context.Context) ([]model.Incident, error) {
	dir, err := fs.ReadDir(dl.Filesystem, dl.Dir)
	if err != nil {
		return nil, err
	}

	var incidents []model.Incident
	for _, entry := range dir {
		if entry.IsDir() {
			continue
		}

		filename := entry.Name()
		if !strings.HasSuffix(filename, ".json") {
			continue
		}

		data, err := fs.ReadFile(dl.Filesystem, path.Join(dl.Dir, filename))
		if err != nil {
			return nil, err
		}

		var fullInc model.FullIncident
		if err := json.Unmarshal(data, &fullInc); err != nil {
			return nil, err
		}

		incidents = append(incidents, fullInc.Info)
	}

	return incidents, nil
}

type DirCSVLoader struct {
	Filesystem fs.FS
	Dir        string
}

func NewDirCSVLoader(f fs.FS, d string) *DirCSVLoader {
	return &DirCSVLoader{
		Filesystem: f,
		Dir:        d,
	}
}

// parseBlocklistCSV expects abuse.ch-style rows:
// first_seen_utc,dst_ip,dst_port,c2_status,last_online,malware
func (cl *DirCSVLoader) Load(ctx context.Context) (*model.BlocklistSnapshot, error) {
	data, err := fs.ReadFile(cl.Filesystem, cl.Dir)
	if err != nil {
		return nil, err
	}
	reader := csv.NewReader(strings.NewReader(string(data)))
	reader.LazyQuotes = true

	snapshot := &model.BlocklistSnapshot{
		MaliciousIPs:     make(map[string]model.BlocklistEntry),
		MaliciousDomains: make(map[string]model.BlocklistEntry),
	}

	first := true
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if first {
			first = false
			if strings.Contains(record[0], "first_seen") {
				continue
			}
		}
		if len(record) < 6 {
			continue
		}

		ip := record[1]
		snapshot.MaliciousIPs[ip] = model.BlocklistEntry{
			Feed:       "abuse.ch",
			Malware:    record[5],
			Confidence: confidenceFromStatus(record[3]),
			DstPort:    record[2],
		}
	}

	return snapshot, nil
}

func confidenceFromStatus(c2Status string) string {
	switch strings.ToLower(strings.TrimSpace(c2Status)) {
	case "online":
		return "high"
	case "offline":
		return "medium"
	default:
		return "low"
	}
}
