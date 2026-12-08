package model

import (
	"encoding/json"
	"fmt"
)

type Series struct {
	ID                                                 int64
	Key, Service, Scope, Name, Desc, Unit, Type, Attrs string
	First, Last                                        int64
	Samples, Valued                                    int64
	Sum, Min, Max, LastV                               float64
	LastRaw                                            string
	Temp                                               int // 1 delta, 2 cumulative
	HCount, HSum, HMin, HMax                           float64
	HasMM                                              bool
	Bounds, Buckets                                    string
}

func (s Series) IsHist() bool {
	return s.Type == "histogram" || s.Type == "exponentialHistogram" || s.Type == "summary"
}

func (s Series) Increase() float64 {
	if s.Temp == 1 {
		return s.Sum
	}
	return s.LastV - s.Min
}

// FormatValue and FormatShort render numbers for display with five and three significant digits.
func FormatValue(v float64) string { return fmt.Sprintf("%.5g", v) }
func FormatShort(v float64) string { return fmt.Sprintf("%.3g", v) }

// Q estimates a quantile from explicit histogram buckets by linear interpolation.
func (s Series) Q(q float64) string {
	var b, c []float64
	json.Unmarshal([]byte(s.Bounds), &b)
	json.Unmarshal([]byte(s.Buckets), &c)
	if len(c) == 0 || len(c) != len(b)+1 {
		return "—"
	}
	total := 0.0
	for _, n := range c {
		total += n
	}
	if total == 0 {
		return "—"
	}
	rank, cum := q*total, 0.0
	for i, n := range c {
		if n > 0 && cum+n >= rank {
			if i >= len(b) {
				return ">" + FormatShort(b[len(b)-1])
			}
			lo := 0.0
			if i > 0 {
				lo = b[i-1]
			} else if b[0] < 0 {
				lo = b[0]
			}
			return FormatShort(lo + (b[i]-lo)*(rank-cum)/n)
		}
		cum += n
	}
	return "—"
}

// Headline and Stats give the type-appropriate summary shown on cards and detail pages.
func (s Series) Headline() (label, value string) {
	switch {
	case s.IsHist():
		if s.HCount > 0 {
			return "MEAN", FormatShort(s.HSum / s.HCount)
		}
		return "MEAN", "—"
	case s.Valued == 0:
		return "LAST", "—"
	case s.Type == "sum" && s.Temp == 1:
		return "TOTAL", FormatValue(s.Sum)
	}
	return "LAST", FormatValue(s.LastV)
}

func (s Series) Stats() [][2]string {
	switch {
	case s.IsHist():
		mx := "—"
		if s.HasMM {
			mx = FormatValue(s.HMax)
		}
		return [][2]string{{"COUNT", fmt.Sprintf("%.0f", s.HCount)}, {"P50", s.Q(0.5)}, {"P95", s.Q(0.95)}, {"MAX", mx}}
	case s.Type == "sum" && s.Valued > 0:
		rate := "—"
		if span := float64(s.Last-s.First) / 1e9; span > 0 && s.Temp != 1 {
			rate = FormatValue(s.Increase() / span)
		}
		return [][2]string{{"INCREASE", FormatValue(s.Increase())}, {"RATE /s", rate}, {"EXPORTS", fmt.Sprint(s.Samples)}}
	case s.Valued > 0:
		return [][2]string{{"MIN", FormatValue(s.Min)}, {"AVG", FormatValue(s.Avg())}, {"MAX", FormatValue(s.Max)}, {"EXPORTS", fmt.Sprint(s.Samples)}}
	}
	return [][2]string{{"EXPORTS", fmt.Sprint(s.Samples)}}
}

func (s Series) Avg() float64 {
	if s.Valued == 0 {
		return 0
	}
	return s.Sum / float64(s.Valued)
}
