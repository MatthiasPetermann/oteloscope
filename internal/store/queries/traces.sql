-- name: ListTraces :many
-- One row per trace. sqlc.arg(scoped) is 1 when a text or service filter is set: the trace then qualifies if
-- any of its spans matches. Time bounds apply to the trace start. sqlc.arg(sort) is one of new, slow, spans, errors;
-- it picks the sort key in the select list because sqlc does not rewrite parameters inside ORDER BY.
SELECT s.trace_id,
       CAST(MIN(s.start_ns) AS INTEGER)           AS start_ns,
       CAST(MAX(s.end_ns) AS INTEGER)             AS end_ns,
       CAST(COUNT(*) AS INTEGER)                  AS spans,
       CAST(COALESCE(SUM(s.error), 0) AS INTEGER) AS errors,
       CAST(COUNT(DISTINCT s.service) AS INTEGER) AS services,
       CAST(COALESCE((SELECT r.name    FROM spans r WHERE r.trace_id = s.trace_id ORDER BY (r.parent_id = '') DESC, r.start_ns LIMIT 1), '') AS TEXT) AS root,
       CAST(COALESCE((SELECT r.service FROM spans r WHERE r.trace_id = s.trace_id ORDER BY (r.parent_id = '') DESC, r.start_ns LIMIT 1), '') AS TEXT) AS root_service,
       CAST(CASE CAST(sqlc.arg(sort) AS TEXT)
              WHEN 'slow'   THEN MAX(s.end_ns) - MIN(s.start_ns)
              WHEN 'spans'  THEN COUNT(*)
              WHEN 'errors' THEN COALESCE(SUM(s.error), 0)
              ELSE MIN(s.start_ns) END AS INTEGER) AS sort_key
FROM spans s
WHERE (CAST(sqlc.arg(scoped) AS INTEGER) = 0 OR s.trace_id IN (
        SELECT t.trace_id FROM spans t
        WHERE (CAST(sqlc.arg(q) AS TEXT) = '' OR t.id IN (SELECT rowid FROM spans_fts WHERE spans_fts MATCH sqlc.arg(q)))
          AND (CAST(sqlc.arg(svc) AS TEXT) = '' OR t.service = sqlc.arg(svc))))
GROUP BY s.trace_id
HAVING (CAST(sqlc.arg(errors_only) AS INTEGER) = 0 OR SUM(s.error) > 0)
   AND MIN(s.start_ns) >= sqlc.arg(since) AND MIN(s.start_ns) <= sqlc.arg(until)
ORDER BY sort_key DESC, start_ns DESC
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: CountTraces :one
SELECT COUNT(*) FROM (
  SELECT 1 FROM spans s
  WHERE (CAST(sqlc.arg(scoped) AS INTEGER) = 0 OR s.trace_id IN (
          SELECT t.trace_id FROM spans t
          WHERE (CAST(sqlc.arg(q) AS TEXT) = '' OR t.id IN (SELECT rowid FROM spans_fts WHERE spans_fts MATCH sqlc.arg(q)))
            AND (CAST(sqlc.arg(svc) AS TEXT) = '' OR t.service = sqlc.arg(svc))))
  GROUP BY s.trace_id
  HAVING (CAST(sqlc.arg(errors_only) AS INTEGER) = 0 OR SUM(s.error) > 0)
     AND MIN(s.start_ns) >= sqlc.arg(since) AND MIN(s.start_ns) <= sqlc.arg(until)
);

-- name: GetTraceSpans :many
SELECT id, trace_id, span_id, parent_id, service, name, kind, start_ns, end_ns, error, status_msg, attrs, raw
FROM spans WHERE trace_id = ? ORDER BY start_ns, id;
