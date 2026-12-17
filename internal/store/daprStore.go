package store

import (
	"context"
	"encoding/json"

	dapr "github.com/dapr/go-sdk/client"
	"github.com/vartemv/triage-agents/internal/model"
)

type DaprStore struct {
	client    dapr.Client
	storeName string
}

func NewDaprStore(client dapr.Client, storeName string) *DaprStore {
	return &DaprStore{client: client, storeName: storeName}
}

func (ds *DaprStore) GetReports(ctx context.Context, incidentID string) (map[string]model.Report, error) {
	item, err := ds.client.GetState(ctx, ds.storeName, incidentID, nil)
	if err != nil {
		return nil, err
	}
	if len(item.Value) == 0 {
		return nil, nil
	}
	var reports map[string]model.Report
	if err := json.Unmarshal(item.Value, &reports); err != nil {
		return nil, err
	}
	return reports, nil
}

func (ds *DaprStore) AddReports(ctx context.Context, incidentID string, agent string, report model.Report) error {
	reports, err := ds.GetReports(ctx, incidentID)
	if err != nil {
		return err
	}

	//TODO possibly somehow get amount of agents to init map for the exact amount of reports
	if reports == nil {
		reports = make(map[string]model.Report)
	}

	reports[agent] = report

	data, err := json.Marshal(reports)
	if err != nil {
		return err
	}

	err = ds.client.SaveState(ctx, ds.storeName, incidentID, data, nil)
	if err != nil {
		return err
	}
	return nil
}
