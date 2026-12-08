package model

// Levels lists log severities in ascending order; the index is the rank used for filtering.
var Levels = []string{"LOG", "TRACE", "DEBUG", "INFO", "WARN", "ERROR", "FATAL"}

// SevRank returns the rank of a severity name (0 for unknown or LOG).
func SevRank(level string) int {
	for i, l := range Levels {
		if l == level {
			return i
		}
	}
	return 0
}
