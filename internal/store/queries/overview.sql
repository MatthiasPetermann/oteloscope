-- name: ListCounters :many
SELECT kind, n, last_ns FROM counters;

-- name: CountSpansByService :many
SELECT service, COUNT(*) AS n, CAST(COALESCE(SUM(error), 0) AS INTEGER) AS errors FROM spans GROUP BY service;

-- name: CountLogsByServiceTotals :many
SELECT service, COUNT(*) AS n, CAST(COALESCE(SUM(CASE WHEN sev >= 5 THEN 1 ELSE 0 END), 0) AS INTEGER) AS errors FROM logs GROUP BY service;

-- name: CountSeriesByService :many
SELECT service, COUNT(*) AS n FROM metric_series GROUP BY service;

-- name: GetTotals :one
SELECT CAST((SELECT COUNT(*) FROM spans) AS INTEGER)                      AS spans,
       CAST((SELECT COUNT(DISTINCT trace_id) FROM spans) AS INTEGER)      AS traces,
       CAST((SELECT COUNT(*) FROM logs) AS INTEGER)                       AS logs,
       CAST((SELECT COUNT(*) FROM metric_series) AS INTEGER)              AS series,
       CAST((SELECT COUNT(*) FROM metric_points) AS INTEGER)              AS points;

-- name: GetDatabaseSize :one
SELECT CAST(page_count * page_size AS INTEGER) AS bytes FROM pragma_page_count, pragma_page_size;

-- name: GetSQLiteVersion :one
SELECT CAST(sqlite_version() AS TEXT) AS version;

-- name: CountRecentErrors :one
-- Error logs and failed spans since a point in time (drives the FLT lamp).
SELECT CAST((SELECT COUNT(*) FROM logs  WHERE sev >= 5 AND ts > sqlc.arg(since)) AS INTEGER)      AS error_logs,
       CAST((SELECT COUNT(*) FROM spans WHERE error = 1 AND start_ns > sqlc.arg(since)) AS INTEGER) AS failed_spans;

-- name: ListRecentFailedSpans :many
SELECT trace_id, service, name, start_ns FROM spans WHERE error = 1 ORDER BY start_ns DESC LIMIT ?;

-- name: ListRecentWarnLogs :many
SELECT ts, service, sev, body FROM logs WHERE sev >= 4 ORDER BY ts DESC LIMIT ?;
