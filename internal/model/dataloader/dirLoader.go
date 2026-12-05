package dataloader

import (
	"context"
	"encoding/json"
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
