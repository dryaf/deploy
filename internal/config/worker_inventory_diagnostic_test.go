package config

import (
	"strings"
	"testing"
)

func TestProviderErrorLocatesWorkerAndRedactsValue(t *testing.T) {
	for _, providers := range []string{"[private-value]", "{telegram: {unexpected: private-value}}"} {
		data := []byte("version: 3\nservers:\n  app: {host: app.invalid}\n  pi: {host: pi.invalid, notification_worker: {providers: " + providers + "}}\n")
		_, err := ParseInventory("server.yaml", data)
		if err == nil || !strings.Contains(err.Error(), "servers.pi.notification_worker.providers") || strings.Contains(err.Error(), "private-value") {
			t.Fatal(err)
		}
	}
}
