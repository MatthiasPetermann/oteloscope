-- name: ListSeries :many
-- Most recently updated first. Time bounds apply to the last sample time.
SELECT id, key, service, scope, name, description, unit, type, attrs, first_ns, last_ns, samples, valued, sum,
       CAST(COALESCE(min, 0)  AS REAL) AS min_val,
       CAST(COALESCE(max, 0)  AS REAL) AS max_val,
       CAST(COALESCE("last", 0) AS REAL) AS last_val,
       last_raw, temp, hcount, hsum, hmin, hmax,
       CAST(COALESCE(bounds, '')  AS TEXT) AS bounds,
       CAST(COALESCE(buckets, '') AS TEXT) AS buckets
FROM metric_series
WHERE (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM series_fts WHERE series_fts MATCH sqlc.arg(q)))
  AND (CAST(sqlc.arg(svc) AS TEXT) = '' OR metric_series.service = sqlc.arg(svc))
  AND (CAST(sqlc.arg(type) AS TEXT) = '' OR metric_series.type = sqlc.arg(type))
  AND last_ns >= sqlc.arg(since) AND last_ns <= sqlc.arg(until)
ORDER BY last_ns DESC, id
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: ListSeriesByName :many
-- Alphabetical by metric name; a fixed order, so cards keep their place between refreshes.
SELECT id, key, service, scope, name, description, unit, type, attrs, first_ns, last_ns, samples, valued, sum,
       CAST(COALESCE(min, 0)  AS REAL) AS min_val,
       CAST(COALESCE(max, 0)  AS REAL) AS max_val,
       CAST(COALESCE("last", 0) AS REAL) AS last_val,
       last_raw, temp, hcount, hsum, hmin, hmax,
       CAST(COALESCE(bounds, '')  AS TEXT) AS bounds,
       CAST(COALESCE(buckets, '') AS TEXT) AS buckets
FROM metric_series
WHERE (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM series_fts WHERE series_fts MATCH sqlc.arg(q)))
  AND (CAST(sqlc.arg(svc) AS TEXT) = '' OR metric_series.service = sqlc.arg(svc))
  AND (CAST(sqlc.arg(type) AS TEXT) = '' OR metric_series.type = sqlc.arg(type))
  AND last_ns >= sqlc.arg(since) AND last_ns <= sqlc.arg(until)
ORDER BY name, metric_series.service, metric_series.type, id
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: ListSeriesBySamples :many
-- Most exports first.
SELECT id, key, service, scope, name, description, unit, type, attrs, first_ns, last_ns, samples, valued, sum,
       CAST(COALESCE(min, 0)  AS REAL) AS min_val,
       CAST(COALESCE(max, 0)  AS REAL) AS max_val,
       CAST(COALESCE("last", 0) AS REAL) AS last_val,
       last_raw, temp, hcount, hsum, hmin, hmax,
       CAST(COALESCE(bounds, '')  AS TEXT) AS bounds,
       CAST(COALESCE(buckets, '') AS TEXT) AS buckets
FROM metric_series
WHERE (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM series_fts WHERE series_fts MATCH sqlc.arg(q)))
  AND (CAST(sqlc.arg(svc) AS TEXT) = '' OR metric_series.service = sqlc.arg(svc))
  AND (CAST(sqlc.arg(type) AS TEXT) = '' OR metric_series.type = sqlc.arg(type))
  AND last_ns >= sqlc.arg(since) AND last_ns <= sqlc.arg(until)
ORDER BY samples DESC, id
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: CountSeries :one
SELECT COUNT(*) FROM metric_series
WHERE (CAST(sqlc.arg(q) AS TEXT) = '' OR id IN (SELECT rowid FROM series_fts WHERE series_fts MATCH sqlc.arg(q)))
  AND (CAST(sqlc.arg(svc) AS TEXT) = '' OR metric_series.service = sqlc.arg(svc))
  AND (CAST(sqlc.arg(type) AS TEXT) = '' OR metric_series.type = sqlc.arg(type))
  AND last_ns >= sqlc.arg(since) AND last_ns <= sqlc.arg(until);

-- name: GetSeries :one
SELECT id, key, service, scope, name, description, unit, type, attrs, first_ns, last_ns, samples, valued, sum,
       CAST(COALESCE(min, 0)  AS REAL) AS min_val,
       CAST(COALESCE(max, 0)  AS REAL) AS max_val,
       CAST(COALESCE("last", 0) AS REAL) AS last_val,
       last_raw, temp, hcount, hsum, hmin, hmax,
       CAST(COALESCE(bounds, '')  AS TEXT) AS bounds,
       CAST(COALESCE(buckets, '') AS TEXT) AS buckets
FROM metric_series WHERE id = ?;

-- name: ListSeriesPoints :many
-- The newest sqlc.arg(lim) points of a series inside the window, oldest first.
SELECT ts, value FROM (
  SELECT ts, value, id FROM metric_points
  WHERE series_id = sqlc.arg(series_id) AND ts >= sqlc.arg(since) AND ts <= sqlc.arg(until)
  ORDER BY ts DESC, id DESC LIMIT sqlc.arg(lim)
) ORDER BY ts, id;

-- name: ListSeriesBuckets :many
SELECT ts, counts FROM metric_buckets
WHERE series_id = sqlc.arg(series_id) AND ts >= sqlc.arg(since) AND ts <= sqlc.arg(until)
ORDER BY ts;

-- name: ListSeriesExemplars :many
SELECT ts, value, trace_id, span_id FROM exemplars
WHERE series_id = sqlc.arg(series_id) AND ts >= sqlc.arg(since) AND ts <= sqlc.arg(until)
ORDER BY ts, id;
