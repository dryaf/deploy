package monitor

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/dryaf/deploy/internal/config"
	"golang.org/x/sys/unix"
	sqlite "modernc.org/sqlite"
)

// History is expendable sample storage. It shares neither a transaction nor a
// database with the authoritative incident/outbox state.
type History struct {
	db     *sql.DB
	store  *Store
	policy config.MonitorHistory
}

func (s *Store) OpenHistory(ctx context.Context, p config.MonitorHistory, readOnly ...bool) (h *History, err error) {
	ro := len(readOnly) > 0 && readOnly[0]
	if s.readOnly && !ro {
		return nil, fmt.Errorf("monitor snapshot cannot open writable history")
	}
	create := false
	flags := os.O_RDWR
	if ro {
		flags = os.O_RDONLY
	}
	f, err := s.dir.Open("history.db", flags, 0)
	if os.IsNotExist(err) && !ro {
		create = true
		f, err = s.dir.Open("history.db", os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	}
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil {
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || st.Uid != uint32(os.Getuid()) || info.Mode().Perm() != 0600 {
			err = fmt.Errorf("unsafe monitoring history")
		}
	}
	if err == nil && !ro {
		err = f.Sync()
	}
	f.Close()
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"history.db-wal", "history.db-shm", "history.db-journal"} {
		side, e := s.dir.Open(name, os.O_RDONLY|unix.O_NONBLOCK, 0)
		if e == nil {
			i, e := side.Stat()
			side.Close()
			if e != nil || i.Mode().Perm() != 0600 || i.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
				return nil, fmt.Errorf("unsafe history sidecar")
			}
		} else if !os.IsNotExist(e) {
			return nil, e
		}
	}
	u := url.URL{Scheme: "file", Path: filepath.Join(fmt.Sprintf("/proc/self/fd/%d", s.dir.File().Fd()), "history.db")}
	u.RawQuery = url.Values{"mode": {"rw"}, "_pragma": {"busy_timeout(1000)", "synchronous(FULL)"}}.Encode()
	if ro {
		u.RawQuery = url.Values{"mode": {"ro"}, "_pragma": {"busy_timeout(1000)", "query_only(ON)"}}.Encode()
	}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	defer func() {
		if err != nil {
			db.Close()
		}
	}()
	if create {
		if _, err = db.ExecContext(ctx, "PRAGMA auto_vacuum=INCREMENTAL; CREATE TABLE metadata(version INTEGER NOT NULL); INSERT INTO metadata VALUES(1); CREATE TABLE samples(id INTEGER PRIMARY KEY, observed_ns INTEGER NOT NULL, probe TEXT NOT NULL, body TEXT NOT NULL); CREATE INDEX samples_time ON samples(observed_ns)"); err != nil {
			return nil, err
		}
	}
	var version int
	if err = db.QueryRowContext(ctx, "SELECT version FROM metadata").Scan(&version); err != nil || version != Version {
		return nil, fmt.Errorf("history schema requires explicit recovery")
	}
	var pagesize int64
	if err = db.QueryRowContext(ctx, "PRAGMA page_size").Scan(&pagesize); err != nil {
		return nil, err
	}
	if !ro {
		if _, err = db.ExecContext(ctx, fmt.Sprintf("PRAGMA journal_mode=WAL; PRAGMA journal_size_limit=%d; PRAGMA wal_autocheckpoint=64", min(p.MaxDatabaseBytes, 4<<20))); err != nil {
			return nil, err
		}
		if err = enforceHistoryBudget(ctx, db, p.MaxDatabaseBytes/pagesize); err != nil {
			return nil, err
		}
	}
	return &History{db: db, store: s, policy: p}, nil
}

func checkpointHistory(ctx context.Context, db *sql.DB) error {
	var busy, log, checkpointed int
	if err := db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &log, &checkpointed); err != nil {
		return err
	}
	if busy != 0 {
		return fmt.Errorf("sample history has an active reader; retry budget enforcement")
	}
	return nil
}

// SQLite refuses to lower max_page_count below its current page count without
// returning an error. Evict oldest samples and shrink first, then verify the
// effective limit. Each deletion is bounded and interruption only loses metrics.
func enforceHistoryBudget(ctx context.Context, db *sql.DB, wanted int64) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		var pages int64
		if err := db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pages); err != nil {
			return err
		}
		if pages <= wanted {
			break
		}
		result, err := db.ExecContext(ctx, "DELETE FROM samples WHERE id IN (SELECT id FROM samples ORDER BY id LIMIT 2048)")
		if err != nil {
			return err
		}
		removed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if err = checkpointHistory(ctx, db); err != nil {
			return err
		}
		if _, err = db.ExecContext(ctx, fmt.Sprintf("PRAGMA incremental_vacuum(%d)", min(pages-wanted, 4096))); err != nil {
			return err
		}
		if err = checkpointHistory(ctx, db); err != nil {
			return err
		}
		var after int64
		if err = db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&after); err != nil {
			return err
		}
		if after >= pages && removed == 0 {
			return fmt.Errorf("sample history cannot meet the requested size limit; explicit history repair required")
		}
	}
	var effective int64
	if err := db.QueryRowContext(ctx, fmt.Sprintf("PRAGMA max_page_count=%d", wanted)).Scan(&effective); err != nil {
		return err
	}
	if effective != wanted {
		return fmt.Errorf("sample history size limit was not applied")
	}
	return checkpointHistory(ctx, db)
}
func (h *History) Close() error { return h.db.Close() }

func (h *History) Append(ctx context.Context, at time.Time, observations []Observation) error {
	err := h.appendBatch(ctx, at, observations)
	var capacity *sqlite.Error
	if !errors.As(err, &capacity) || capacity.Code()&255 != 13 {
		return err
	}
	// Page pressure evicts samples only. Keep the control/outbox database out
	// of this recovery path, and retry one bounded batch after durable pruning.
	if _, pruneErr := h.db.ExecContext(ctx, "DELETE FROM samples WHERE id IN (SELECT id FROM samples ORDER BY id LIMIT 2048)"); pruneErr != nil {
		return pruneErr
	}
	if _, pruneErr := h.db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE); PRAGMA incremental_vacuum(128)"); pruneErr != nil {
		return pruneErr
	}
	return h.appendBatch(ctx, at, observations)
}

func (h *History) appendBatch(ctx context.Context, at time.Time, observations []Observation) error {
	retention, _ := time.ParseDuration(h.policy.Retention)
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "DELETE FROM samples WHERE observed_ns < ?", at.Add(-retention).UnixNano()); err != nil {
		return err
	}
	keep := max(0, h.policy.MaxSamples-len(observations))
	if _, err = tx.ExecContext(ctx, "DELETE FROM samples WHERE id NOT IN (SELECT id FROM samples ORDER BY id DESC LIMIT ?)", keep); err != nil {
		return err
	}
	var fs unix.Statfs_t
	if err = unix.Fstatfs(int(h.store.dir.File().Fd()), &fs); err != nil {
		return err
	}
	if float64(fs.Bavail)*float64(fs.Bsize) < float64(h.policy.MinFreeBytes) {
		if err = tx.Commit(); err != nil {
			return err
		}
		return fmt.Errorf("sample history paused: free-space reserve")
	}
	for _, o := range observations {
		if err = o.Validate(); err != nil {
			return err
		}
		raw, e := json.Marshal(o)
		if e != nil {
			return e
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO samples(observed_ns,probe,body) VALUES(?,?,?)", o.At.UnixNano(), o.Key, string(raw)); err != nil {
			return fmt.Errorf("sample history capacity reached: %w", err)
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	_, err = h.db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE); PRAGMA incremental_vacuum(128)")
	return err
}

func (h *History) Query(ctx context.Context, probe string, after time.Time, limit int) ([]Observation, error) {
	if limit < 1 || limit > 1000 {
		return nil, fmt.Errorf("history limit must be 1..1000")
	}
	rows, err := h.db.QueryContext(ctx, "SELECT body FROM samples WHERE observed_ns>=? AND (?='' OR probe=?) ORDER BY id DESC LIMIT ?", after.UnixNano(), probe, probe, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Observation{}
	for rows.Next() {
		var raw string
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		var o Observation
		if err = json.Unmarshal([]byte(raw), &o); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}
