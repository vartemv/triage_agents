package store

import (
	"context"
	"encoding/json"
	"log"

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
	if err != nil {
		log.Printf("[CacheStore] GetReport failed key=%s: %v", key, err)
	} else {
		log.Printf("[CacheStore] GetReport key=%s found=%v report=%+v", key, found, report)
	}
	return found, report, err
}

func (cds *CacheDaprStore) AddReport(ctx context.Context, key string, report model.Report) error {

	_, _, etag, err := cds.getReport(ctx, key)
	if err != nil {
		log.Printf("[CacheStore] AddReport read failed key=%s: %v", key, err)
		return err
	}

	data, err := json.Marshal(report)
	if err != nil {
		return err
	}

	err = cds.client.SaveStateWithETag(ctx, cds.storeName, key, data, etag,
		map[string]string{"ttlInSeconds": "60"},
		dapr.WithConcurrency(dapr.StateConcurrencyFirstWrite))

	if err == nil {
		log.Printf("[CacheStore] AddReport committed key=%s", key)
		return nil
	}
	if status.Code(err) == codes.Aborted {
		log.Printf("[CacheStore] AddReport conflict key=%s, someone else already cached a value, ignoring", key)
		return nil
	}

	log.Printf("[CacheStore] AddReport write failed key=%s: %v", key, err)
	return err

}
