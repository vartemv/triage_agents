// Package daprutil provides small helpers shared by the agent/orchestrator
// entrypoints for talking to the local Dapr sidecar.
package daprutil

import (
	"log"
	"time"

	dapr "github.com/dapr/go-sdk/client"
)

// MustNewClient blocks, retrying with a fixed interval, until the local Dapr
// sidecar is reachable, then returns a client - or calls log.Fatal if it
// never comes up within maxWait. A cold dapr.NewClient() has no retry of its
// own, but the sidecar routinely takes a few seconds longer to finish
// initializing than the app's own Go binary (at stack startup, or after a
// killed sidecar container is restarted), so a single failed attempt isn't
// a real failure.
func MustNewClient() dapr.Client {
	const (
		maxWait  = 60 * time.Second
		interval = 2 * time.Second
	)
	deadline := time.Now().Add(maxWait)
	var lastErr error
	for time.Now().Before(deadline) {
		client, err := dapr.NewClient()
		if err == nil {
			return client
		}
		lastErr = err
		time.Sleep(interval)
	}
	log.Fatalf("could not connect to dapr sidecar after %s: %v", maxWait, lastErr)
	return nil
}
