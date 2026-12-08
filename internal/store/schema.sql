-- oteloscope storage schema. Applied at start (every statement is idempotent) and read by sqlc.

CREATE TABLE IF NOT EXISTS spans (
  id         INTEGER PRIMARY KEY,
  trace_id   TEXT    NOT NULL,
  span_id    TEXT    NOT NULL DEFAULT '',
  parent_id  TEXT    NOT NULL DEFAULT '',
  service    TEXT    NOT NULL DEFAULT '',
  name       TEXT    NOT NULL DEFAULT '',
  kind       TEXT    NOT NULL DEFAULT '',
  start_ns   INTEGER NOT NULL DEFAULT 0,
  end_ns     INTEGER NOT NULL DEFAULT 0,
  error      INTEGER NOT NULL DEFAULT 0,
  status_msg TEXT    NOT NULL DEFAULT '',
  attrs      TEXT    NOT NULL DEFAULT '{}',
  raw        TEXT    NOT NULL DEFAULT ''
);
-- Covering indexes: list pages, counters and the lamps only read these, never the wide rows (attrs, raw).
CREATE INDEX IF NOT EXISTS spans_trace_cov   ON spans(trace_id, start_ns, end_ns, error, service);
CREATE INDEX IF NOT EXISTS spans_start_err   ON spans(start_ns, error);
CREATE INDEX IF NOT EXISTS spans_service_ts  ON spans(service, start_ns, error);
CREATE INDEX IF NOT EXISTS spans_link        ON spans(trace_id, span_id, service);
CREATE INDEX IF NOT EXISTS spans_edge        ON spans(parent_id, trace_id, service, start_ns, end_ns, error);

CREATE TABLE IF NOT EXISTS logs (
  id       INTEGER PRIMARY KEY,
  ts       INTEGER NOT NULL DEFAULT 0,
  service  TEXT    NOT NULL DEFAULT '',
  severity TEXT    NOT NULL DEFAULT '',
  sev      INTEGER NOT NULL DEFAULT 0,
  body     TEXT    NOT NULL DEFAULT '',
  trace_id TEXT    NOT NULL DEFAULT '',
  span_id  TEXT    NOT NULL DEFAULT '',
  attrs    TEXT    NOT NULL DEFAULT '{}',
  raw      TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS logs_ts_sev     ON logs(ts, sev);
CREATE INDEX IF NOT EXISTS logs_service_ts ON logs(service, ts, sev);
CREATE INDEX IF NOT EXISTS logs_trace      ON logs(trace_id);

-- One row per metric series key, updated with an upsert for every data point.
CREATE TABLE IF NOT EXISTS metric_series (
  id          INTEGER PRIMARY KEY,
  key         TEXT    NOT NULL UNIQUE,
  service     TEXT    NOT NULL DEFAULT '',
  scope       TEXT    NOT NULL DEFAULT '',
  name        TEXT    NOT NULL DEFAULT '',
  description TEXT    NOT NULL DEFAULT '',
  unit        TEXT    NOT NULL DEFAULT '',
  type        TEXT    NOT NULL DEFAULT '',
  attrs       TEXT    NOT NULL DEFAULT '{}',
  first_ns    INTEGER NOT NULL DEFAULT 0,
  last_ns     INTEGER NOT NULL DEFAULT 0,
  samples     INTEGER NOT NULL DEFAULT 0,
  valued      INTEGER NOT NULL DEFAULT 0,
  sum         REAL    NOT NULL DEFAULT 0,
  min         REAL,
  max         REAL,
  last        REAL,
  last_raw    TEXT    NOT NULL DEFAULT '',
  temp        INTEGER NOT NULL DEFAULT 0,
  hcount      REAL    NOT NULL DEFAULT 0,
  hsum        REAL    NOT NULL DEFAULT 0,
  hmin        REAL,
  hmax        REAL,
  bounds      TEXT,
  buckets     TEXT
);
CREATE INDEX IF NOT EXISTS series_service ON metric_series(service);
CREATE INDEX IF NOT EXISTS series_last    ON metric_series(last_ns);

CREATE TABLE IF NOT EXISTS metric_points (
  id        INTEGER PRIMARY KEY,
  series_id INTEGER NOT NULL REFERENCES metric_series(id) ON DELETE CASCADE,
  ts        INTEGER NOT NULL DEFAULT 0,
  value     REAL    NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS points_series ON metric_points(series_id, ts);

CREATE TABLE IF NOT EXISTS exemplars (
  id        INTEGER PRIMARY KEY,
  series_id INTEGER NOT NULL REFERENCES metric_series(id) ON DELETE CASCADE,
  ts        INTEGER NOT NULL DEFAULT 0,
  value     REAL    NOT NULL DEFAULT 0,
  trace_id  TEXT    NOT NULL DEFAULT '',
  span_id   TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS exemplars_series ON exemplars(series_id, ts);

-- Per-export bucket distribution of explicit-bounds histograms (latency heat map).
CREATE TABLE IF NOT EXISTS metric_buckets (
  id        INTEGER PRIMARY KEY,
  series_id INTEGER NOT NULL REFERENCES metric_series(id) ON DELETE CASCADE,
  ts        INTEGER NOT NULL DEFAULT 0,
  counts    TEXT    NOT NULL DEFAULT '[]'
);
CREATE INDEX IF NOT EXISTS buckets_series ON metric_buckets(series_id, ts);

CREATE TABLE IF NOT EXISTS counters (
  kind    TEXT    PRIMARY KEY,
  n       INTEGER NOT NULL DEFAULT 0,
  last_ns INTEGER NOT NULL DEFAULT 0
);

-- Full-text search (external content tables, kept in sync by triggers).
CREATE VIRTUAL TABLE IF NOT EXISTS spans_fts USING fts5(name, service, trace_id, span_id, attrs, status_msg, content='spans', content_rowid='id');
CREATE TRIGGER IF NOT EXISTS spans_ai AFTER INSERT ON spans BEGIN
  INSERT INTO spans_fts(rowid,name,service,trace_id,span_id,attrs,status_msg) VALUES(new.id,new.name,new.service,new.trace_id,new.span_id,new.attrs,new.status_msg);
END;
CREATE TRIGGER IF NOT EXISTS spans_ad AFTER DELETE ON spans BEGIN
  INSERT INTO spans_fts(spans_fts,rowid,name,service,trace_id,span_id,attrs,status_msg) VALUES('delete',old.id,old.name,old.service,old.trace_id,old.span_id,old.attrs,old.status_msg);
END;

CREATE VIRTUAL TABLE IF NOT EXISTS logs_fts USING fts5(body, service, severity, trace_id, attrs, content='logs', content_rowid='id');
CREATE TRIGGER IF NOT EXISTS logs_ai AFTER INSERT ON logs BEGIN
  INSERT INTO logs_fts(rowid,body,service,severity,trace_id,attrs) VALUES(new.id,new.body,new.service,new.severity,new.trace_id,new.attrs);
END;
CREATE TRIGGER IF NOT EXISTS logs_ad AFTER DELETE ON logs BEGIN
  INSERT INTO logs_fts(logs_fts,rowid,body,service,severity,trace_id,attrs) VALUES('delete',old.id,old.body,old.service,old.severity,old.trace_id,old.attrs);
END;

CREATE VIRTUAL TABLE IF NOT EXISTS series_fts USING fts5(name, service, unit, type, attrs, description, content='metric_series', content_rowid='id');
CREATE TRIGGER IF NOT EXISTS series_ai AFTER INSERT ON metric_series BEGIN
  INSERT INTO series_fts(rowid,name,service,unit,type,attrs,description) VALUES(new.id,new.name,new.service,new.unit,new.type,new.attrs,new.description);
END;
CREATE TRIGGER IF NOT EXISTS series_ad AFTER DELETE ON metric_series BEGIN
  INSERT INTO series_fts(series_fts,rowid,name,service,unit,type,attrs,description) VALUES('delete',old.id,old.name,old.service,old.unit,old.type,old.attrs,old.description);
END;
