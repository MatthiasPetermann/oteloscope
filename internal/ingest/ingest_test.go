package ingest

import "testing"

func TestSeverity(t *testing.T) {
	if severity("warn", 0) != "WARN" || severity("", 21) != "FATAL" || severity("", 0) != "LOG" {
		t.Fatal("severity mapping")
	}
}

func TestDecodeJSONLogs(t *testing.T) {
	b, err := Decode(Logs, []byte(`{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"api"}}]},"scopeLogs":[{"logRecords":[{"severityText":"ERROR","body":{"stringValue":"boom"},"traceId":"abc"}]}]}]}`), false)
	if err != nil || len(b.Logs) != 1 {
		t.Fatalf("%+v %v", b, err)
	}
	if l := b.Logs[0]; l.Service != "api" || l.Severity != "ERROR" || l.Body != "boom" || l.TraceID != "abc" {
		t.Fatalf("%+v", l)
	}
}

func TestDecodeRejectsGarbage(t *testing.T) {
	if _, err := Decode(Traces, []byte("not json"), false); err == nil {
		t.Fatal("invalid JSON must fail")
	}
	if _, err := Decode(Traces, []byte("null"), false); err == nil {
		t.Fatal("an empty payload must fail")
	}
	if _, err := Decode(Traces, []byte{0xff, 0xff, 0xff}, true); err == nil {
		t.Fatal("invalid protobuf must fail")
	}
}
