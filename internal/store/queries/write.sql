-- Statements used by Store.Insert and Store.Clear.

-- name: InsertSpan :exec
INSERT INTO spans (trace_id, span_id, parent_id, service, name, kind, start_ns, end_ns, error, status_msg, attrs, raw)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: InsertLog :exec
INSERT INTO logs (ts, service, severity, sev, body, trace_id, span_id, attrs, raw)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetSeriesHistState :one
-- Totals of a histogram series before the point being applied (the point is diffed or merged against them).
SELECT temp, last_ns, hcount, hsum, hmin, hmax,
       CAST(COALESCE(bounds, '') AS TEXT)  AS bounds,
       CAST(COALESCE(buckets, '') AS TEXT) AS buckets
FROM metric_series WHERE key = ?;

-- name: UpsertSeries :one
-- Creates the series for a key or folds one more data point into its running statistics.
INSERT INTO metric_series (key, service, scope, name, description, unit, type, attrs, first_ns, last_ns, samples, valued, sum, min, max, last, last_raw)
VALUES (sqlc.arg(key), sqlc.arg(service), sqlc.arg(scope), sqlc.arg(name), sqlc.arg(description), sqlc.arg(unit), sqlc.arg(type), sqlc.arg(attrs),
        sqlc.arg(ts), sqlc.arg(ts), 1, sqlc.arg(valued), sqlc.arg(value), sqlc.narg(observed), sqlc.narg(observed), sqlc.narg(observed), sqlc.arg(last_raw))
ON CONFLICT (key) DO UPDATE SET
  samples  = samples + 1,
  valued   = valued + excluded.valued,
  sum      = sum + excluded.sum,
  first_ns = MIN(first_ns, excluded.first_ns),
  min      = CASE WHEN excluded.valued = 0 THEN min WHEN min IS NULL THEN excluded.min ELSE MIN(min, excluded.min) END,
  max      = CASE WHEN excluded.valued = 0 THEN max WHEN max IS NULL THEN excluded.max ELSE MAX(max, excluded.max) END,
  last     = CASE WHEN excluded.valued = 1 AND excluded.last_ns >= last_ns THEN excluded.last ELSE last END,
  last_raw = CASE WHEN excluded.last_ns >= last_ns THEN excluded.last_raw ELSE last_raw END,
  last_ns  = MAX(last_ns, excluded.last_ns)
RETURNING id;

-- name: UpdateSeriesHist :exec
UPDATE metric_series
SET temp = sqlc.arg(temp), hcount = sqlc.arg(hcount), hsum = sqlc.arg(hsum),
    hmin = sqlc.narg(hmin), hmax = sqlc.narg(hmax), bounds = sqlc.arg(bounds), buckets = sqlc.arg(buckets)
WHERE id = sqlc.arg(id);

-- name: UpdateSeriesTemporality :exec
UPDATE metric_series SET temp = sqlc.arg(temp) WHERE id = sqlc.arg(id) AND temp != sqlc.arg(temp);

-- name: InsertBuckets :exec
INSERT INTO metric_buckets (series_id, ts, counts) VALUES (?, ?, ?);

-- name: TrimBuckets :exec
-- Keeps the newest sqlc.arg(keep) rows of a series.
DELETE FROM metric_buckets
WHERE metric_buckets.series_id = sqlc.arg(series_id)
  AND metric_buckets.id <= COALESCE((SELECT b.id FROM metric_buckets b WHERE b.series_id = sqlc.arg(series_id) ORDER BY b.id DESC LIMIT 1 OFFSET sqlc.arg(keep)), 0);

-- name: InsertExemplar :exec
INSERT INTO exemplars (series_id, ts, value, trace_id, span_id) VALUES (?, ?, ?, ?, ?);

-- name: TrimExemplars :exec
DELETE FROM exemplars
WHERE exemplars.series_id = sqlc.arg(series_id)
  AND exemplars.id <= COALESCE((SELECT e.id FROM exemplars e WHERE e.series_id = sqlc.arg(series_id) ORDER BY e.id DESC LIMIT 1 OFFSET sqlc.arg(keep)), 0);

-- name: InsertPoint :exec
INSERT INTO metric_points (series_id, ts, value) VALUES (?, ?, ?);

-- name: TrimPoints :exec
DELETE FROM metric_points
WHERE metric_points.series_id = sqlc.arg(series_id)
  AND metric_points.id <= COALESCE((SELECT p.id FROM metric_points p WHERE p.series_id = sqlc.arg(series_id) ORDER BY p.id DESC LIMIT 1 OFFSET sqlc.arg(keep)), 0);

-- name: BumpCounter :exec
INSERT INTO counters (kind, n, last_ns) VALUES (?, ?, ?)
ON CONFLICT (kind) DO UPDATE SET n = n + excluded.n, last_ns = excluded.last_ns;

-- name: PruneSpans :exec
-- Ids grow monotonically, so "older than the newest keep ids" is a cheap index probe.
DELETE FROM spans WHERE id <= (SELECT MAX(s.id) FROM spans s) - sqlc.arg(keep);

-- name: PruneLogs :exec
DELETE FROM logs WHERE id <= (SELECT MAX(l.id) FROM logs l) - sqlc.arg(keep);

-- name: DeleteAllSpans :exec
DELETE FROM spans;

-- name: DeleteAllLogs :exec
DELETE FROM logs;

-- name: DeleteAllSeries :exec
DELETE FROM metric_series;

-- name: DeleteAllCounters :exec
DELETE FROM counters;
