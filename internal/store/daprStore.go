package store

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math/rand/v2"
	"time"

	dapr "github.com/dapr/go-sdk/client"
	"github.com/vartemv/triage-agents/internal/model"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type DaprStore struct {
	client     dapr.Client
	storeName  string
	maxRetries int
}

func NewDaprStore(client dapr.Client, storeName string, maxRetries int) *DaprStore {
	return &DaprStore{client: client, storeName: storeName, maxRetries: maxRetries}
}

func (ds *DaprStore) getReports(ctx context.Context, incidentID string) (map[string]model.Report, string, error) {
	item, err := ds.client.GetState(ctx, ds.storeName, incidentID, nil)

	if err != nil {
		return nil, "", err
	}
	if len(item.Value) == 0 {
		return nil, item.Etag, nil
	}
	var reports map[string]model.Report
	if err := json.Unmarshal(item.Value, &reports); err != nil {
		return nil, "", err
	}
	return reports, item.Etag, nil
}

func (ds *DaprStore) GetReports(ctx context.Context, incidentID string) (map[string]model.Report, error) {
	reports, _, err := ds.getReports(ctx, incidentID)
	return reports, err
}

func (ds *DaprStore) AddReport(ctx context.Context, incidentID string, agent string, report model.Report) error {
	log.Printf("[ReportStore] AddReports incident=%s agent=%s report=%+v", incidentID, agent, report)

	for attempt := range ds.maxRetries {
		reports, etag, err := ds.getReports(ctx, incidentID)
		if err != nil {
			log.Printf("[ReportStore] AddReports read failed incident=%s attempt=%d: %v", incidentID, attempt, err)
			return err
		}

		//TODO possibly somehow get amount of agents to init map for the exact amount of reports
		if reports == nil {
			reports = make(map[string]model.Report)
		}

		if _, exists := reports[agent]; exists {
			return nil
		}
		reports[agent] = report

		data, err := json.Marshal(reports)
		if err != nil {
			return err
		}

		err = ds.client.SaveStateWithETag(ctx, ds.storeName, incidentID, data, etag, nil,
			dapr.WithConcurrency(dapr.StateConcurrencyFirstWrite))

		if err != nil {
			if status.Code(err) == codes.Aborted {
				log.Printf("[ReportStore] AddReports conflict incident=%s agent=%s attempt=%d, retrying", incidentID, agent, attempt)
				backoff := time.Duration(1<<attempt)*10*time.Millisecond + time.Duration(rand.IntN(20))*time.Millisecond
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(backoff):
					continue
				}
			}
			log.Printf("[ReportStore] AddReports write failed incident=%s agent=%s: %v", incidentID, agent, err)
			return err
		}
		log.Printf("[ReportStore] AddReports committed incident=%s agent=%s", incidentID, agent)
		return nil
	}
	return fmt.Errorf("failed to update state after %d attempts due to concurrent modifications", ds.maxRetries)
}
