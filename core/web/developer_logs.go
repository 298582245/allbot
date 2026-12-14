package web

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type developerLogStore struct {
	db            *sql.DB
	jobs          chan func()
	done          chan struct{}
	mu            sync.RWMutex
	closed        bool
	dropped       atomic.Uint64
	cleanupFailed atomic.Bool
}

func openDeveloperLogs(dir string) *developerLogStore {
	if os.MkdirAll(dir, 0700) != nil {
		return nil
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "requests.db")+"?_pragma=busy_timeout(3000)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return nil
	}
	db.SetMaxOpenConns(6)
	_, err = db.Exec(`PRAGMA auto_vacuum=FULL;
		PRAGMA journal_mode=WAL;
		CREATE TABLE IF NOT EXISTS requests (
			id INTEGER PRIMARY KEY, app_id TEXT NOT NULL, app_name TEXT NOT NULL,
			day TEXT NOT NULL, requested_at TEXT NOT NULL, entry TEXT NOT NULL
		);
		CREATE INDEX IF NOT EXISTS requests_time ON requests(requested_at);
		CREATE INDEX IF NOT EXISTS requests_day ON requests(day,requested_at);
		CREATE INDEX IF NOT EXISTS requests_app ON requests(app_id,requested_at);
		CREATE INDEX IF NOT EXISTS requests_app_day ON requests(app_id,day,requested_at);
		CREATE TABLE IF NOT EXISTS settings (id INTEGER PRIMARY KEY, days INTEGER NOT NULL);
		INSERT OR IGNORE INTO settings VALUES(1,30);`)
	if err != nil {
		db.Close()
		return nil
	}
	store := &developerLogStore{db: db, jobs: make(chan func(), 256), done: make(chan struct{})}
	go store.run()
	return store
}

func (store *developerLogStore) run() {
	defer close(store.done)
	defer store.db.Close()
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	store.cleanupFailed.Store(store.cleanup() != nil)
	for {
		select {
		case job, ok := <-store.jobs:
			if !ok {
				return
			}
			job()
		case <-ticker.C:
			store.cleanupFailed.Store(store.cleanup() != nil)
		}
	}
}

func (store *developerLogStore) close() {
	store.mu.Lock()
	if !store.closed {
		store.closed = true
		close(store.jobs)
	}
	store.mu.Unlock()
	<-store.done
}

func (store *developerLogStore) enqueue(job func()) bool {
	store.mu.RLock()
	defer store.mu.RUnlock()
	if !store.closed {
		select {
		case store.jobs <- job:
			return true
		default:
		}
	}
	return false
}

func (store *developerLogStore) record(build func() developerLogEntry) {
	if !store.enqueue(func() {
		entry := build()
		data, err := json.Marshal(entry)
		if err == nil {
			_, err = store.db.Exec(`INSERT INTO requests(app_id,app_name,day,requested_at,entry) VALUES(?,?,?,?,?)`,
				entry.AppID, entry.AppName, entry.Time[:10], entry.Time, string(data))
		}
		if err != nil {
			store.dropped.Add(1)
		}
	}) {
		store.dropped.Add(1)
	}
}

func (store *developerLogStore) retention() (int, error) {
	var days int
	err := store.db.QueryRow(`SELECT days FROM settings WHERE id=1`).Scan(&days)
	return days, err
}

func (store *developerLogStore) cleanup() error {
	days, err := store.retention()
	if err != nil || days <= 0 {
		return err
	}
	cutoff := time.Now().AddDate(0, 0, 1-days).Format(logDateLayout)
	_, err = store.db.Exec(`DELETE FROM requests WHERE day < ?`, cutoff)
	return err
}

func (s *Server) changeDeveloperLogs(w http.ResponseWriter, r *http.Request, change func(*developerLogStore) error) {
	store := s.developerLogs
	done := make(chan error, 1)
	if store == nil || !store.enqueue(func() { done <- change(store) }) {
		s.jsonError(w, "应用日志暂不可用", http.StatusServiceUnavailable)
		return
	}
	select {
	case err := <-done:
		if err != nil {
			s.jsonError(w, "应用日志操作失败", http.StatusInternalServerError)
			return
		}
		s.jsonSuccess(w, nil)
	case <-r.Context().Done():
	}
}

func (s *Server) handleDeveloperLogSettings(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Days *int `json:"retention_days"`
	}
	if decodeDeveloperJSON(r, &input) != nil || input.Days == nil || *input.Days < 0 || *input.Days > 3650 {
		s.jsonError(w, "保留天数必须为 0 至 3650 的整数", http.StatusBadRequest)
		return
	}
	s.changeDeveloperLogs(w, r, func(store *developerLogStore) error {
		_, err := store.db.Exec(`UPDATE settings SET days=? WHERE id=1`, *input.Days)
		return err
	})
}

func (s *Server) handleClearDeveloperLogs(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("all") != "true" || len(r.URL.Query()) != 1 {
		s.jsonError(w, "请明确确认清空全部应用日志", http.StatusBadRequest)
		return
	}
	s.changeDeveloperLogs(w, r, func(store *developerLogStore) error {
		_, err := store.db.Exec(`DELETE FROM requests`)
		return err
	})
}

func (s *Server) developerLogFilter(w http.ResponseWriter, r *http.Request) (string, []any, bool) {
	w.Header().Set("Cache-Control", "no-store")
	if s.developerLogs == nil {
		s.jsonError(w, "应用日志存储不可用，请检查 developer-logs 目录", http.StatusServiceUnavailable)
		return "", nil, false
	}
	query := r.URL.Query()
	where := " WHERE 1=1"
	var args []any
	if app := query.Get("app_id"); app != "" {
		where += " AND app_id=?"
		args = append(args, app)
	}
	if day := query.Get("date"); day != "" {
		if _, err := parseLogDate(day); err != nil {
			s.jsonError(w, err.Error(), http.StatusBadRequest)
			return "", nil, false
		}
		where += " AND day=?"
		args = append(args, day)
	}
	return where, args, true
}

type developerLogApp struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (store *developerLogStore) apps(ctx context.Context) ([]developerLogApp, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT app_id,app_name FROM requests GROUP BY app_id ORDER BY app_name,app_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	apps := []developerLogApp{}
	for rows.Next() {
		var app developerLogApp
		if err := rows.Scan(&app.ID, &app.Name); err != nil {
			return nil, err
		}
		apps = append(apps, app)
	}
	return apps, rows.Err()
}

func (s *Server) handleDeveloperLogs(w http.ResponseWriter, r *http.Request) {
	where, args, ok := s.developerLogFilter(w, r)
	if !ok {
		return
	}
	store := s.developerLogs
	query := r.URL.Query()
	if keyword := strings.TrimSpace(query.Get("keyword")); keyword != "" {
		where += ` AND EXISTS (SELECT 1 FROM json_each(requests.entry) AS field WHERE instr(lower(field.value), lower(?)) > 0)`
		args = append(args, keyword)
	}
	page, _ := strconv.Atoi(query.Get("page"))
	size, _ := strconv.Atoi(query.Get("page_size"))
	page, size = normalizeLogPage(page, min(size, 100))
	fail := func() { s.jsonError(w, "读取应用日志失败", http.StatusInternalServerError) }
	ctx := r.Context()
	days, err := store.retention()
	if err != nil {
		fail()
		return
	}
	apps, err := store.apps(ctx)
	if err != nil {
		fail()
		return
	}
	var total int
	if err := store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM requests`+where, args...).Scan(&total); err != nil {
		fail()
		return
	}
	page = min(page, max(1, (total+size-1)/size))
	rows, err := store.db.QueryContext(ctx, `SELECT entry FROM requests`+where+` ORDER BY requested_at DESC,id DESC LIMIT ? OFFSET ?`, append(args, size, (page-1)*size)...)
	if err != nil {
		fail()
		return
	}
	defer rows.Close()
	items := []json.RawMessage{}
	for rows.Next() {
		var entry []byte
		if err := rows.Scan(&entry); err != nil {
			fail()
			return
		}
		items = append(items, entry)
	}
	if rows.Err() != nil {
		fail()
		return
	}
	s.jsonSuccess(w, map[string]any{"items": items, "apps": apps, "page": page, "page_size": size,
		"total": total, "retention_days": days, "dropped": store.dropped.Load(), "cleanup_failed": store.cleanupFailed.Load()})
}

func (s *Server) handleDeveloperLogDownload(w http.ResponseWriter, r *http.Request) {
	where, args, ok := s.developerLogFilter(w, r)
	if !ok {
		return
	}
	rows, err := s.developerLogs.db.QueryContext(r.Context(), `SELECT day,entry FROM requests`+where+` ORDER BY day,requested_at,id`, args...)
	if err != nil {
		s.jsonError(w, "读取应用日志失败", http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	archive := zip.NewWriter(w)
	var output io.Writer
	var currentDay string
	for rows.Next() {
		var day, entry string
		if rows.Scan(&day, &entry) != nil {
			return
		}
		if day != currentDay {
			if output == nil {
				w.Header().Set("Content-Type", "application/zip")
				w.Header().Set("Content-Disposition", `attachment; filename="developer-app-logs.zip"`)
			}
			output, err = archive.Create(day + ".jsonl")
			if err != nil {
				return
			}
			currentDay = day
		}
		if _, err := fmt.Fprintln(output, entry); err != nil {
			return
		}
	}
	if rows.Err() != nil {
		if output == nil {
			s.jsonError(w, "读取应用日志失败", http.StatusInternalServerError)
		}
		return
	}
	if output == nil {
		s.jsonError(w, "没有可下载的应用日志", http.StatusNotFound)
		return
	}
	archive.Close()
}
