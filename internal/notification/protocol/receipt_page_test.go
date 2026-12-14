package protocol

import (
	"encoding/json"
	"testing"
)

func TestReceiptPageWireFormat(t *testing.T) {
	const wire = `{"receipts":[{"position":1,"event_id":"e","sequence":2,"state":"accepted","at":"2026-01-02T03:04:05Z"}],"cursor":{"identity":{"worker":"w","recovery":"r"},"producer":{"id":"monitor-worker","epoch":"e"},"position":1}}`
	var page ReceiptPage
	if err := json.Unmarshal([]byte(wire), &page); err != nil {
		t.Fatal(err)
	}
	if raw, err := json.Marshal(page); err != nil || string(raw) != wire {
		t.Fatal(string(raw), err)
	}
}
