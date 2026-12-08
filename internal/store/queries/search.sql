-- Suggestions for the command palette. sqlc.arg(q) is an FTS5 MATCH expression.

-- name: SuggestSeries :many
SELECT id, name, service, type FROM metric_series
WHERE id IN (SELECT rowid FROM series_fts WHERE series_fts MATCH CAST(sqlc.arg(q) AS TEXT))
ORDER BY last_ns DESC LIMIT 5;

-- name: SuggestSpans :many
SELECT trace_id, name, service, CAST(MAX(start_ns) AS INTEGER) AS latest FROM spans
WHERE id IN (SELECT rowid FROM spans_fts WHERE spans_fts MATCH CAST(sqlc.arg(q) AS TEXT))
GROUP BY name, service ORDER BY MAX(start_ns) DESC LIMIT 5;

-- name: SuggestLogs :many
SELECT body, service, severity FROM logs
WHERE id IN (SELECT rowid FROM logs_fts WHERE logs_fts MATCH CAST(sqlc.arg(q) AS TEXT))
ORDER BY ts DESC LIMIT 4;
