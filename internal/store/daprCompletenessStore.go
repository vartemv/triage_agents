package store

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	dapr "github.com/dapr/go-sdk/client"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type DaprCompletenessStore struct {
	client     dapr.Client
	storeName  string
	maxRetries int
}

func NewDaprCompletenessStore(client dapr.Client, storeName string, maxRetries int) *DaprCompletenessStore {
	return &DaprCompletenessStore{client: client, storeName: storeName, maxRetries: maxRetries}
}

func (cds *DaprCompletenessStore) getRecord(ctx context.Context, key string) (CompletenessRecord, string, error) {
	item, err := cds.client.GetState(ctx, cds.storeName, key, nil)

	if err != nil {
		return CompletenessRecord{}, "", err
	}
	if len(item.Value) == 0 {
		return CompletenessRecord{}, "", nil
	}
	var record CompletenessRecord
	if err := json.Unmarshal(item.Value, &record); err != nil {
		return CompletenessRecord{}, "", err
	}
	return record, item.Etag, nil
}

func isComplete(s CompletenessRecord) bool {
	if s.ExpectedSet == nil {
		return false
	}

	for _, agentName := range s.ExpectedSet {
		if _, ok := s.Findings[agentName]; !ok {
			return false
		}
	}
	return true
}

func (cds *DaprCompletenessStore) updateCAS(ctx context.Context, op, incidentID string, mutate func(*CompletenessRecord)) (nowComplete, processed bool, expectedSet []string, err error) {
	for attempt := 0; attempt < cds.maxRetries; attempt++ {
		record, etag, err := cds.getRecord(ctx, incidentID)
		if err != nil {
			log.Printf("[CompletenessStore] %s read failed incident=%s attempt=%d: %v", op, incidentID, attempt, err)
			return false, false, nil, err
		}

		if record.Findings == nil {
			record.Findings = make(map[string]bool)
		}
		mutate(&record)
		nowComplete = isComplete(record)

		data, err := json.Marshal(record)
		if err != nil {
			return false, false, nil, err
		}

		err = cds.client.SaveStateWithETag(ctx, cds.storeName, incidentID, data, etag,
			map[string]string{"ttlInSeconds": "600"},
			dapr.WithConcurrency(dapr.StateConcurrencyFirstWrite))
		if err == nil {
			log.Printf("[CompletenessStore] %s committed incident=%s nowComplete=%v alreadyProcessed=%v record=%+v",
				op, incidentID, nowComplete, record.Processed, record)
			return nowComplete, record.Processed, record.ExpectedSet, nil
		}
		if status.Code(err) != codes.Aborted {
			log.Printf("[CompletenessStore] %s write failed incident=%s: %v", op, incidentID, err)
			return false, false, nil, err
		}
		log.Printf("[CompletenessStore] %s conflict incident=%s attempt=%d, retrying", op, incidentID, attempt)
	}
	return false, false, nil, fmt.Errorf("failed to update completeness record %q after %d attempts", incidentID, cds.maxRetries)
}

func (cds *DaprCompletenessStore) MarkProcessed(ctx context.Context, incidentID string) error {
	log.Printf("[CompletenessStore] MarkProcessed incident=%s", incidentID)
	_, _, _, err := cds.updateCAS(ctx, "MarkProcessed", incidentID, func(r *CompletenessRecord) {
		r.Processed = true
	})
	return err
}

func (cds *DaprCompletenessStore) AddFinding(ctx context.Context, incidentID, agentName string) (wasComplete, processed bool, expectedSet []string, err error) {
	log.Printf("[CompletenessStore] AddFinding incident=%s agent=%s", incidentID, agentName)
	return cds.updateCAS(ctx, "AddFinding", incidentID, func(r *CompletenessRecord) {
		r.Findings[agentName] = true
	})
}

func (cds *DaprCompletenessStore) SetExpected(ctx context.Context, incidentID string, expectedSet []string) (wasComplete, processed bool, err error) {
	log.Printf("[CompletenessStore] SetExpected incident=%s expectedSet=%v", incidentID, expectedSet)
	wasComplete, processed, _, err = cds.updateCAS(ctx, "SetExpected", incidentID, func(r *CompletenessRecord) {
		r.ExpectedSet = expectedSet
	})
	return wasComplete, processed, err
}
