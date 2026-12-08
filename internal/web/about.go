package web

import (
	"strings"

	"oteloscope/internal/buildinfo"
)

const (
	author      = "Matthias Petermann"
	copyright   = "2026"
	htmxVersion = "4.0.2"
)

type About struct {
	Version, Commit, Built, Go, SQLite, HTMX, Author, Year string
	Model, Serial                                          string
	Bars                                                   []Bar
	BarW                                                   int
}

// Bar is one bar of the serial-number barcode on the nameplate.
type Bar struct{ X, W int }

// deviceType is the type designation engraved on the nameplate and the control panels.
const deviceType = "OTL-3000"

// barcode renders text as a deterministic bar pattern (not a standard symbology, just the look of one):
// every byte becomes eight modules, runs of set modules become bars, framed by guard bars.
func barcode(text string) (bars []Bar, width int) {
	bits := []bool{true, false, true, false}
	for _, b := range []byte(strings.ToUpper(text)) {
		for i := 7; i >= 0; i-- {
			bits = append(bits, b>>uint(i)&1 == 1)
		}
		bits = append(bits, false)
	}
	bits = append(bits, true, false, true, true)
	for i := 0; i < len(bits); {
		if !bits[i] {
			i++
			continue
		}
		j := i
		for j < len(bits) && bits[j] {
			j++
		}
		bars = append(bars, Bar{X: i, W: j - i})
		i = j
	}
	return bars, len(bits)
}

func buildAbout(sqlite string) About {
	in := buildinfo.Read()
	a := About{Model: deviceType, Version: in.Version, Commit: in.Commit, Built: in.Built, Go: in.Go, SQLite: sqlite, HTMX: htmxVersion, Author: author, Year: copyright}
	a.Serial = strings.ToUpper(strings.TrimSuffix(a.Commit, "+dirty"))
	if a.Serial == "—" || a.Serial == "" {
		a.Serial = "DEV"
	}
	a.Bars, a.BarW = barcode(deviceType + a.Serial)
	return a
}
