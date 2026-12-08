// Package store persists telemetry in SQLite and answers the queries behind the UI.
//
// All SQL lives in schema.sql and queries/*.sql; the typed Go code in sqlcgen is generated from them by
// sqlc (see sqlc.yaml in the repository root and `make generate`).
package store

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"strings"
	"sync"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, registers itself as "sqlite"

	"oteloscope/internal/store/sqlcgen"
)

//go:embed schema.sql
var schema string

// pointsPerSeries is how many recent data points (and bucket rows) are kept per metric series.
const pointsPerSeries = 1000

// Store is the SQLite-backed telemetry store. It is safe for concurrent use.
type Store struct {
	db     *sql.DB
	q      *sqlcgen.Queries
	retain int

	// wmu serialises writers: SQLite allows one at a time, and its busy handler is not fair,
	// so concurrent exporters would otherwise starve each other until busy_timeout expires.
	wmu sync.Mutex
}

// Open opens (and, if needed, creates) the database at path. retain caps the number of spans and of logs kept;
// the oldest records beyond it are dropped on insert. Use ":memory:" for a throwaway database.
func Open(path string, retain int) (*Store, error) {
	dsn := "file:" + path + "?_txlock=immediate&_pragma=busy_timeout(30000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if path == ":memory:" {
		db.SetMaxOpenConns(1)
	} else {
		db.SetMaxOpenConns(4)
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	return &Store{db: db, q: sqlcgen.New(db), retain: retain}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// SQLiteVersion reports the version of the SQLite library in use.
func (s *Store) SQLiteVersion(ctx context.Context) (string, error) {
	return s.q.GetSQLiteVersion(ctx)
}

// Clear deletes all stored telemetry.
func (s *Store) Clear(ctx context.Context) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := s.q.WithTx(tx)
	for _, del := range []func(context.Context) error{q.DeleteAllSpans, q.DeleteAllLogs, q.DeleteAllSeries, q.DeleteAllCounters} {
		if err := del(ctx); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// FTSQuery turns free text into an FTS5 prefix query that requires every term; "" means no text filter.
func FTSQuery(text string) string {
	terms := []string{}
	for _, t := range strings.Fields(text) {
		t = strings.ReplaceAll(t, `"`, "")
		if t != "" {
			terms = append(terms, `"`+t+`"*`)
		}
	}
	return strings.Join(terms, " ")
}

// Query selects records for the list and aggregate views. Zero values mean "no filter".
type Query struct {
	Text       string // free text; every term must match as a prefix
	Service    string
	Trace      string // trace id (logs)
	MinSev     int    // minimum log severity rank, see model.SevRank
	Type       string // metric type
	Sort       string // view specific, e.g. "slow" for traces or "name" for series
	ErrorsOnly bool   // traces with at least one failed span
	Since      int64  // time window in unix nanoseconds; 0 leaves that side open
	Until      int64
	Limit      int
	Offset     int
}

func (q Query) until() int64 {
	if q.Until == 0 {
		return 1<<63 - 1
	}
	return q.Until
}

func (q Query) fts() string { return FTSQuery(q.Text) }
