-- name: ListEdges :many
-- The service call graph: spans whose parent belongs to another service, grouped per caller and callee.
-- CROSS JOIN pins the join order (child first, parent through the span_id index).
SELECT p.service AS caller, c.service AS callee, COUNT(*) AS calls,
       CAST(COALESCE(SUM(c.error), 0) AS INTEGER) AS errors,
       CAST(AVG(c.end_ns - c.start_ns) AS INTEGER) AS avg_ns,
       c.trace_id AS last_trace, CAST(MAX(c.start_ns) AS INTEGER) AS last_start
FROM spans c CROSS JOIN spans p ON p.trace_id = c.trace_id AND p.span_id = c.parent_id
WHERE c.parent_id <> '' AND p.service <> c.service AND c.start_ns >= sqlc.arg(since) AND c.start_ns <= sqlc.arg(until)
GROUP BY p.service, c.service
ORDER BY COUNT(*) DESC, p.service, c.service;

-- name: ListEdgeTimeline :many
-- Cross-service calls per time bucket: bucket = (start - lo) * buckets / span.
SELECT CAST((c.start_ns - sqlc.arg(lo)) * sqlc.arg(buckets) / sqlc.arg(span) AS INTEGER) AS bucket,
       p.service AS caller, c.service AS callee, COUNT(*) AS calls,
       CAST(COALESCE(SUM(c.error), 0) AS INTEGER) AS errors
FROM spans c CROSS JOIN spans p ON p.trace_id = c.trace_id AND p.span_id = c.parent_id
WHERE c.parent_id <> '' AND p.service <> c.service AND c.start_ns >= sqlc.arg(lo) AND c.start_ns <= sqlc.arg(hi)
GROUP BY 1, p.service, c.service;

-- name: GetSpanExtent :one
SELECT CAST(COALESCE(MIN(start_ns), 0) AS INTEGER) AS lo, CAST(COALESCE(MAX(start_ns), 0) AS INTEGER) AS hi FROM spans;

-- name: ListSpanTraffic :many
-- Spans per service and time bin, with failures, for the TV wall display.
SELECT service, CAST((start_ns - sqlc.arg(lo)) / sqlc.arg(step) AS INTEGER) AS bin, COUNT(*) AS n,
       CAST(COALESCE(SUM(error), 0) AS INTEGER) AS errors
FROM spans
WHERE start_ns >= sqlc.arg(lo) AND start_ns <= sqlc.arg(hi)
GROUP BY 1, 2;

-- name: ListLogTraffic :many
SELECT service, COUNT(*) AS n FROM logs WHERE ts >= sqlc.arg(lo) AND ts <= sqlc.arg(hi) GROUP BY service;
