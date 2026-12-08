package model

import "testing"

func TestSevRank(t *testing.T) {
	if SevRank("ERROR") != 5 || SevRank("INFO") != 3 || SevRank("nonsense") != 0 || SevRank("") != 0 {
		t.Fatal("severity ranks")
	}
}

func TestSeriesQuantile(t *testing.T) {
	s := Series{Type: "histogram", Bounds: "[1,2,4]", Buckets: "[0,10,0,0]"}
	if got := s.Q(0.5); got != "1.5" {
		t.Fatalf("p50 = %s", got)
	}
	if (Series{Type: "gauge"}).Q(0.5) != "—" {
		t.Fatal("no buckets, no quantile")
	}
}
