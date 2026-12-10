package dataloader

import (
	"context"
	"fmt"
	"net/url"

	"github.com/vartemv/triage-agents/internal/model"
)

// IncidentLoader abstracts where IncidentBundles come from (disk, raw binetflow, HTTP, Dapr state).
type IncidentLoader interface {
	Load(ctx context.Context) ([]model.Incident, error)
}

// NewFromURI acts as a single factory so callers select data sources via config/CLI flags.
// Examples:
//   - "dir://bundles/incidents"
//   - "file://bundles/incidents/inc-01.json"
//   - "binetflow://data/capture.binetflow"
//   - "http://localhost:9000/incidents"
func NewFromURI(rawURI string) (IncidentLoader, error) {
	u, err := url.Parse(rawURI)
	if err != nil {
		return nil, fmt.Errorf("invalid source uri %q: %w", rawURI, err)
	}

	path := u.Host + u.Path
	switch u.Scheme {
	case "dir", "":
		return &DirJSONLoader{Dir: path}, nil
	default:
		return nil, fmt.Errorf("unsupported dataloader scheme: %s", u.Scheme)
	}
}

type BlocklistLoader interface {
	Load(ctx context.Context) (*model.BlocklistSnapshot, error)
}

func NewBlocklistFromURI(rawURI string) (BlocklistLoader, error) {
	u, err := url.Parse(rawURI)
	if err != nil {
		return nil, fmt.Errorf("invalid source uri %q: %w", rawURI, err)
	}

	path := u.Host + u.Path
	switch u.Scheme {
	case "dir", "":
		return &DirCSVLoader{Dir: path}, nil
	default:
		return nil, fmt.Errorf("unsupported dataloader scheme: %s", u.Scheme)
	}
}
