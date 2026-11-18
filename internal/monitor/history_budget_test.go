package monitor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dryaf/deploy/internal/notification/protocol"
)

func TestLowerHistoryBudgetShrinksBeforePolicyCommitAndPreservesAuthority(t *testing.T) {
	ctx := context.Background()
	r := fixtureRuntime(t)
	path := filepath.Join(t.TempDir(), "monitor")
	s, err := Open(path, true, r)
	if err != nil {
		t.Fatal(err)
	}
	before := protocol.Hash(s.State)
	h, err := s.OpenHistory(ctx, r.Policy.History)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	items := make([]Observation, 9000)
	for i := range items {
		values := map[string]float64{}
		for j := 0; j < 8; j++ {
			values[fmt.Sprintf("value_%d", j)] = 1e17
		}
		items[i] = Observation{Key: "probe/" + strings.Repeat("a", 240), At: at.Add(time.Duration(i) * time.Nanosecond), OK: true, Reason: "ok", Values: values}
	}
	if err = h.Append(ctx, at, items); err != nil {
		t.Fatal(err)
	}
	if err = h.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(path, "history.db"))
	if err != nil || info.Size() <= 4<<20 {
		t.Fatal("fixture is not above the new cap", err)
	}
	if protocol.Hash(s.State) != before {
		t.Fatal("building history changed incident authority")
	}
	s.Close()
	after := r
	after.Policy.History.MaxDatabaseBytes = 4 << 20
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err = Update(cancelled, path, r, after, at.Add(time.Second)); err == nil {
		t.Fatal("cancelled shrink committed the new policy")
	}
	s, err = Open(path, false, r)
	if err != nil || protocol.Hash(s.State) != before {
		t.Fatal("failed shrink changed authority", err)
	}
	s.Close()
	if err = Update(ctx, path, r, after, at.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path, false, after)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	h, err = s.OpenHistory(ctx, after.Policy.History)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	for i := 0; i < 3; i++ {
		if err = h.Append(ctx, at.Add(2*time.Second), items[len(items)-1:]); err != nil {
			t.Fatal(err)
		}
	}
	var pages, size, cap int64
	if err = h.db.QueryRow("PRAGMA page_count").Scan(&pages); err != nil {
		t.Fatal(err)
	}
	if err = h.db.QueryRow("PRAGMA page_size").Scan(&size); err != nil {
		t.Fatal(err)
	}
	if err = h.db.QueryRow("PRAGMA max_page_count").Scan(&cap); err != nil {
		t.Fatal(err)
	}
	info, err = os.Stat(filepath.Join(path, "history.db"))
	if err != nil || pages*size > 4<<20 || cap*size != 4<<20 || info.Size() > 4<<20 {
		t.Fatal("new cap was not enforced physically and logically", pages*size, cap*size, info, err)
	}
	var count int
	if err = h.db.QueryRow("SELECT count(*) FROM samples").Scan(&count); err != nil || count == 0 || count >= 9000 {
		t.Fatal("shrink did not retain a bounded recent tail", count, err)
	}
	var oldest string
	if err = h.db.QueryRow("SELECT body FROM samples ORDER BY id LIMIT 1").Scan(&oldest); err != nil || !strings.Contains(oldest, "value_0") {
		t.Fatal("retained history is unreadable", err)
	}
}
