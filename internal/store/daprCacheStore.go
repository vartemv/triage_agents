package store

import (
	"context"
	"encoding/json"

	dapr "github.com/dapr/go-sdk/client"
	"github.com/vartemv/triage-agents/internal/model"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type CacheDaprStore struct {
	client    dapr.Client
	storeName string
}

func NewCacheDaprStore(client dapr.Client, storeName string) *CacheDaprStore {
	return &CacheDaprStore{client: client, storeName: storeName}
}

func (cds *CacheDaprStore) getReport(ctx context.Context, key string) (bool, model.Report, string, error) {
	item, err := cds.client.GetState(ctx, cds.storeName, key, nil)

	if err != nil {
		return false, model.Report{}, "", err
	}
	if len(item.Value) == 0 {
		return false, model.Report{}, item.Etag, err
	}
	var report model.Report
	if err := json.Unmarshal(item.Value, &report); err != nil {
		return false, model.Report{}, "", err
	}
	return true, report, item.Etag, nil
}
func (cds *CacheDaprStore) GetReport(ctx context.Context, key string) (bool, model.Report, error) {
	found, report, _, err := cds.getReport(ctx, key)
	return found, report, err
}

func (cds *CacheDaprStore) AddReport(ctx context.Context, key string, report model.Report) error {

	_, _, etag, err := cds.getReport(ctx, key)
	if err != nil {
		return err
	}

	data, err := json.Marshal(report)
	if err != nil {
		return err
	}

	err = cds.client.SaveStateWithETag(ctx, cds.storeName, key, data, etag, nil,
		dapr.WithConcurrency(dapr.StateConcurrencyFirstWrite))

	if err == nil || status.Code(err) == codes.Aborted {
		return nil
	}

	return err

}
