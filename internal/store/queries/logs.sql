-- Log queries. The filter combinations that matter for index choice are separate statements:
-- all logs (time index), logs of one service (service+time index) and logs of one trace (trace index).
-- Optional filters use the "empty means off" idiom, e.g. (sqlc.arg(q) = '' OR ...).

-- name: ListLogs :many
SELECT id, ts, service, severity, sev, body, trace_id, span_id, attrs, raw FROM logs
WHERE (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM logs_fts WHERE logs_fts MATCH sqlc.arg(q)))
  AND sev >= sqlc.arg(min_sev) AND ts >= sqlc.arg(since) AND ts <= sqlc.arg(until)
ORDER BY ts DESC, id DESC
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: ListLogsOldestFirst :many
SELECT id, ts, service, severity, sev, body, trace_id, span_id, attrs, raw FROM logs
WHERE (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM logs_fts WHERE logs_fts MATCH sqlc.arg(q)))
  AND sev >= sqlc.arg(min_sev) AND ts >= sqlc.arg(since) AND ts <= sqlc.arg(until)
ORDER BY ts, id
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: CountLogs :one
SELECT COUNT(*) FROM logs
WHERE (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM logs_fts WHERE logs_fts MATCH sqlc.arg(q)))
  AND sev >= sqlc.arg(min_sev) AND ts >= sqlc.arg(since) AND ts <= sqlc.arg(until);

-- name: ListLogsByService :many
SELECT id, ts, service, severity, sev, body, trace_id, span_id, attrs, raw FROM logs
WHERE logs.service = sqlc.arg(svc)
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM logs_fts WHERE logs_fts MATCH sqlc.arg(q)))
  AND sev >= sqlc.arg(min_sev) AND ts >= sqlc.arg(since) AND ts <= sqlc.arg(until)
ORDER BY ts DESC, id DESC
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: ListLogsByServiceOldestFirst :many
SELECT id, ts, service, severity, sev, body, trace_id, span_id, attrs, raw FROM logs
WHERE logs.service = sqlc.arg(svc)
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM logs_fts WHERE logs_fts MATCH sqlc.arg(q)))
  AND sev >= sqlc.arg(min_sev) AND ts >= sqlc.arg(since) AND ts <= sqlc.arg(until)
ORDER BY ts, id
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: CountLogsByService :one
SELECT COUNT(*) FROM logs
WHERE logs.service = sqlc.arg(svc)
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM logs_fts WHERE logs_fts MATCH sqlc.arg(q)))
  AND sev >= sqlc.arg(min_sev) AND ts >= sqlc.arg(since) AND ts <= sqlc.arg(until);

-- name: ListLogsByTrace :many
SELECT id, ts, service, severity, sev, body, trace_id, span_id, attrs, raw FROM logs
WHERE logs.trace_id = sqlc.arg(trace)
  AND (CAST(sqlc.arg(svc) AS TEXT) = '' OR logs.service = sqlc.arg(svc))
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM logs_fts WHERE logs_fts MATCH sqlc.arg(q)))
  AND sev >= sqlc.arg(min_sev) AND ts >= sqlc.arg(since) AND ts <= sqlc.arg(until)
ORDER BY ts DESC, id DESC
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: ListLogsByTraceOldestFirst :many
SELECT id, ts, service, severity, sev, body, trace_id, span_id, attrs, raw FROM logs
WHERE logs.trace_id = sqlc.arg(trace)
  AND (CAST(sqlc.arg(svc) AS TEXT) = '' OR logs.service = sqlc.arg(svc))
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM logs_fts WHERE logs_fts MATCH sqlc.arg(q)))
  AND sev >= sqlc.arg(min_sev) AND ts >= sqlc.arg(since) AND ts <= sqlc.arg(until)
ORDER BY ts, id
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: CountLogsByTrace :one
SELECT COUNT(*) FROM logs
WHERE logs.trace_id = sqlc.arg(trace)
  AND (CAST(sqlc.arg(svc) AS TEXT) = '' OR logs.service = sqlc.arg(svc))
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM logs_fts WHERE logs_fts MATCH sqlc.arg(q)))
  AND sev >= sqlc.arg(min_sev) AND ts >= sqlc.arg(since) AND ts <= sqlc.arg(until);

-- Narrow variants for the pattern view: only the columns needed to group messages.

-- name: LogMessages :many
SELECT ts, service, severity, sev, body FROM logs
WHERE (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM logs_fts WHERE logs_fts MATCH sqlc.arg(q)))
  AND sev >= sqlc.arg(min_sev) AND ts >= sqlc.arg(since) AND ts <= sqlc.arg(until)
ORDER BY ts DESC
LIMIT sqlc.arg(lim);

-- name: LogMessagesByService :many
SELECT ts, service, severity, sev, body FROM logs
WHERE logs.service = sqlc.arg(svc)
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM logs_fts WHERE logs_fts MATCH sqlc.arg(q)))
  AND sev >= sqlc.arg(min_sev) AND ts >= sqlc.arg(since) AND ts <= sqlc.arg(until)
ORDER BY ts DESC
LIMIT sqlc.arg(lim);

-- name: LogMessagesByTrace :many
SELECT ts, service, severity, sev, body FROM logs
WHERE logs.trace_id = sqlc.arg(trace)
  AND (CAST(sqlc.arg(svc) AS TEXT) = '' OR logs.service = sqlc.arg(svc))
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM logs_fts WHERE logs_fts MATCH sqlc.arg(q)))
  AND sev >= sqlc.arg(min_sev) AND ts >= sqlc.arg(since) AND ts <= sqlc.arg(until)
ORDER BY ts DESC
LIMIT sqlc.arg(lim);
