// A disposable application for Deploy's container end-to-end tests.
package main

import (
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed index.html
var page []byte

type todo struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Done  bool   `json:"done"`
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--verify-restore" {
		if err := verifyRestore(); err != nil {
			log.Fatal(err)
		}
		return
	}
	file := os.Getenv("DB_PATH")
	if file == "" {
		file = "/data/todo.db"
	}
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		log.Fatal(err)
	}
	db, err := sql.Open("sqlite", file)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;
CREATE TABLE IF NOT EXISTS todos (id INTEGER PRIMARY KEY, title TEXT NOT NULL, done INTEGER NOT NULL DEFAULT 0);`); err != nil {
		log.Fatal(err)
	}
	if err := os.Chmod(file, 0600); err != nil {
		log.Fatal(err)
	}
	// Deliberately destructive migration in this disposable E2E application.
	// A file-only application rollback must never claim to undo this change.
	if os.Getenv("E2E_MIGRATION") == "drop-todos" {
		if _, err := db.Exec("DROP TABLE todos; PRAGMA wal_checkpoint(TRUNCATE);"); err != nil {
			log.Fatal(err)
		}
		log.Fatal("E2E irreversible migration completed; candidate startup failed")
	}
	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	server := &http.Server{Addr: addr, Handler: todoHandler(db), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}
	log.Printf("Disposable todo fixture listening on %s", addr)
	log.Fatal(server.ListenAndServe())
}

func todoHandler(db *sql.DB) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		var one int
		if err := db.QueryRowContext(r.Context(), "SELECT 1").Scan(&one); err != nil {
			http.Error(w, "database unavailable", 503)
			return
		}
		version := os.Getenv("E2E_RELEASE")
		if version == "" {
			version = "v0.0.1"
		}
		jsonReply(w, 200, map[string]string{"status": "ok", "database": "sqlite", "release": version})
	})
	mux.HandleFunc("GET /api/todos", func(w http.ResponseWriter, r *http.Request) {
		rows, err := db.QueryContext(r.Context(), "SELECT id,title,done FROM todos ORDER BY id")
		if err != nil {
			http.Error(w, "read failed", 500)
			return
		}
		defer rows.Close()
		items := []todo{}
		for rows.Next() {
			var item todo
			if err := rows.Scan(&item.ID, &item.Title, &item.Done); err != nil {
				http.Error(w, "read failed", 500)
				return
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			http.Error(w, "read failed", 500)
			return
		}
		jsonReply(w, 200, items)
	})
	mux.HandleFunc("POST /api/todos", func(w http.ResponseWriter, r *http.Request) {
		var item todo
		if !readJSON(w, r, &item) {
			return
		}
		item.Title = strings.TrimSpace(item.Title)
		if len(item.Title) == 0 || len(item.Title) > 200 {
			http.Error(w, "title must be 1–200 bytes", 400)
			return
		}
		result, err := db.ExecContext(r.Context(), "INSERT INTO todos(title) VALUES (?)", item.Title)
		if err != nil {
			http.Error(w, "write failed", 500)
			return
		}
		item.ID, _ = result.LastInsertId()
		item.Done = false
		jsonReply(w, 201, item)
	})
	mux.HandleFunc("PATCH /api/todos/{id}", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Done bool `json:"done"`
		}
		if !readJSON(w, r, &body) {
			return
		}
		change(w, r, db, "UPDATE todos SET done=? WHERE id=?", body.Done)
	})
	mux.HandleFunc("DELETE /api/todos/{id}", func(w http.ResponseWriter, r *http.Request) { change(w, r, db, "DELETE FROM todos WHERE id=?") })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host && origin != "https://"+r.Host {
			http.Error(w, "foreign origin", 403)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func readJSON(w http.ResponseWriter, r *http.Request, value any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		http.Error(w, "invalid JSON", 400)
		return false
	}
	return true
}
func jsonReply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value)
}
func change(w http.ResponseWriter, r *http.Request, db *sql.DB, query string, args ...any) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		http.Error(w, "invalid id", 400)
		return
	}
	result, err := db.ExecContext(r.Context(), query, append(args, id)...)
	if err != nil {
		http.Error(w, "write failed", 500)
		return
	}
	count, err := result.RowsAffected()
	if err != nil {
		http.Error(w, "write failed", 500)
		return
	}
	if count == 0 {
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(204)
}
func verifyRestore() error {
	file := os.Getenv("DEPLOY_RESTORE_DATABASE")
	if file == "" {
		return fmt.Errorf("DEPLOY_RESTORE_DATABASE is required")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	db, err := sql.Open("sqlite", "file:"+file+"?mode=ro")
	if err != nil {
		return err
	}
	defer db.Close()
	var integrity string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil {
		return err
	}
	if integrity != "ok" {
		return fmt.Errorf("integrity check failed")
	}
	// Initialize and query the actual application handler against the selected
	// snapshot, without needing a network socket in the restore sandbox.
	response := httptest.NewRecorder()
	todoHandler(db).ServeHTTP(response, httptest.NewRequest("GET", "/api/todos", nil))
	var items []todo
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &items) != nil || len(items) == 0 {
		return fmt.Errorf("restored application must serve at least one todo")
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"schema": 1, "input_sha256": hex.EncodeToString(sum[:]), "application_started": true, "query_ok": true, "application_version": "e2e-todo-v1", "database_schema": "todos-v1"})
}
