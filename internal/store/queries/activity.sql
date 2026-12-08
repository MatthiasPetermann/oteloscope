-- Activity histograms: one row per time bin with the record count and the failures among them.
-- sqlc.arg(lo) is the window start and sqlc.arg(width) the bin width in nanoseconds. Filters follow the
-- "empty means off" idiom; as with the log lists, service and trace filters have their own statements so the
-- matching index is used.

-- name: LogActivity :many
SELECT CAST((ts - sqlc.arg(lo)) / sqlc.arg(width) AS INTEGER) AS bin,
       COUNT(*) AS n,
       CAST(COALESCE(SUM(CASE WHEN sev >= 5 THEN 1 ELSE 0 END), 0) AS INTEGER) AS errors
FROM logs
WHERE ts >= sqlc.arg(lo) AND ts <= sqlc.arg(hi) AND sev >= sqlc.arg(min_sev)
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM logs_fts WHERE logs_fts MATCH sqlc.arg(q)))
GROUP BY 1;

-- name: LogActivityByService :many
SELECT CAST((ts - sqlc.arg(lo)) / sqlc.arg(width) AS INTEGER) AS bin,
       COUNT(*) AS n,
       CAST(COALESCE(SUM(CASE WHEN sev >= 5 THEN 1 ELSE 0 END), 0) AS INTEGER) AS errors
FROM logs
WHERE logs.service = sqlc.arg(svc) AND ts >= sqlc.arg(lo) AND ts <= sqlc.arg(hi) AND sev >= sqlc.arg(min_sev)
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM logs_fts WHERE logs_fts MATCH sqlc.arg(q)))
GROUP BY 1;

-- name: LogActivityByTrace :many
SELECT CAST((ts - sqlc.arg(lo)) / sqlc.arg(width) AS INTEGER) AS bin,
       COUNT(*) AS n,
       CAST(COALESCE(SUM(CASE WHEN sev >= 5 THEN 1 ELSE 0 END), 0) AS INTEGER) AS errors
FROM logs
WHERE logs.trace_id = sqlc.arg(trace)
  AND (CAST(sqlc.arg(svc) AS TEXT) = '' OR logs.service = sqlc.arg(svc))
  AND ts >= sqlc.arg(lo) AND ts <= sqlc.arg(hi) AND sev >= sqlc.arg(min_sev)
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM logs_fts WHERE logs_fts MATCH sqlc.arg(q)))
GROUP BY 1;

-- name: LogExtent :one
-- Row count and time extent of the logs matching the filters, to size the window when none is given.
SELECT COUNT(*) AS n, CAST(COALESCE(MIN(ts), 0) AS INTEGER) AS lo, CAST(COALESCE(MAX(ts), 0) AS INTEGER) AS hi
FROM logs
WHERE sev >= sqlc.arg(min_sev)
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM logs_fts WHERE logs_fts MATCH sqlc.arg(q)));

-- name: LogExtentByService :one
SELECT COUNT(*) AS n, CAST(COALESCE(MIN(ts), 0) AS INTEGER) AS lo, CAST(COALESCE(MAX(ts), 0) AS INTEGER) AS hi
FROM logs
WHERE logs.service = sqlc.arg(svc) AND sev >= sqlc.arg(min_sev)
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM logs_fts WHERE logs_fts MATCH sqlc.arg(q)));

-- name: LogExtentByTrace :one
SELECT COUNT(*) AS n, CAST(COALESCE(MIN(ts), 0) AS INTEGER) AS lo, CAST(COALESCE(MAX(ts), 0) AS INTEGER) AS hi
FROM logs
WHERE logs.trace_id = sqlc.arg(trace)
  AND (CAST(sqlc.arg(svc) AS TEXT) = '' OR logs.service = sqlc.arg(svc))
  AND sev >= sqlc.arg(min_sev)
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM logs_fts WHERE logs_fts MATCH sqlc.arg(q)));

-- name: SpanActivity :many
SELECT CAST((start_ns - sqlc.arg(lo)) / sqlc.arg(width) AS INTEGER) AS bin,
       COUNT(*) AS n,
       CAST(COALESCE(SUM(error), 0) AS INTEGER) AS errors
FROM spans
WHERE start_ns >= sqlc.arg(lo) AND start_ns <= sqlc.arg(hi)
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM spans_fts WHERE spans_fts MATCH sqlc.arg(q)))
GROUP BY 1;

-- name: SpanActivityByService :many
SELECT CAST((start_ns - sqlc.arg(lo)) / sqlc.arg(width) AS INTEGER) AS bin,
       COUNT(*) AS n,
       CAST(COALESCE(SUM(error), 0) AS INTEGER) AS errors
FROM spans
WHERE spans.service = sqlc.arg(svc) AND start_ns >= sqlc.arg(lo) AND start_ns <= sqlc.arg(hi)
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM spans_fts WHERE spans_fts MATCH sqlc.arg(q)))
GROUP BY 1;

-- name: SpanExtent :one
SELECT COUNT(*) AS n, CAST(COALESCE(MIN(start_ns), 0) AS INTEGER) AS lo, CAST(COALESCE(MAX(start_ns), 0) AS INTEGER) AS hi
FROM spans
WHERE (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM spans_fts WHERE spans_fts MATCH sqlc.arg(q)));

-- name: SpanExtentByService :one
SELECT COUNT(*) AS n, CAST(COALESCE(MIN(start_ns), 0) AS INTEGER) AS lo, CAST(COALESCE(MAX(start_ns), 0) AS INTEGER) AS hi
FROM spans
WHERE spans.service = sqlc.arg(svc)
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM spans_fts WHERE spans_fts MATCH sqlc.arg(q)));

-- name: PointActivity :many
SELECT CAST((p.ts - sqlc.arg(lo)) / sqlc.arg(width) AS INTEGER) AS bin, COUNT(*) AS n
FROM metric_points p JOIN metric_series s ON s.id = p.series_id
WHERE p.ts >= sqlc.arg(lo) AND p.ts <= sqlc.arg(hi)
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR s.id IN (SELECT rowid FROM series_fts WHERE series_fts MATCH sqlc.arg(q)))
  AND (CAST(sqlc.arg(svc) AS TEXT) = '' OR s.service = sqlc.arg(svc))
  AND (CAST(sqlc.arg(type) AS TEXT) = '' OR s.type = sqlc.arg(type))
GROUP BY 1;

-- name: PointExtent :one
SELECT COUNT(*) AS n, CAST(COALESCE(MIN(p.ts), 0) AS INTEGER) AS lo, CAST(COALESCE(MAX(p.ts), 0) AS INTEGER) AS hi
FROM metric_points p JOIN metric_series s ON s.id = p.series_id
WHERE (CAST(sqlc.arg(q) AS TEXT) = '' OR s.id IN (SELECT rowid FROM series_fts WHERE series_fts MATCH sqlc.arg(q)))
  AND (CAST(sqlc.arg(svc) AS TEXT) = '' OR s.service = sqlc.arg(svc))
  AND (CAST(sqlc.arg(type) AS TEXT) = '' OR s.type = sqlc.arg(type));
