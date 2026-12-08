package web

import (
	"fmt"
	"html/template"
	"strings"
)

// Seven-segment rendering. Glyphs live once in an inline SVG sprite (<symbol>) in the layout;
// every readout is a tiny <svg> of <use> references, so it needs no web font and morphs cleanly.
// Segments: a=top, b=top-right, c=bottom-right, d=bottom, e=bottom-left, f=top-left, g=middle.
var segGlyphs = map[rune]string{
	'0': "abcdef", '1': "bc", '2': "abdeg", '3': "abcdg", '4': "bcfg", '5': "acdfg", '6': "acdefg", '7': "abc", '8': "abcdefg", '9': "abcdfg",
	'-': "g", '_': "d", ' ': "", 'A': "abcefg", 'b': "cdefg", 'C': "adef", 'c': "deg", 'd': "bcdeg", 'E': "adefg", 'F': "aefg",
	'H': "bcefg", 'h': "cefg", 'L': "def", 'n': "ceg", 'o': "cdeg", 'P': "abefg", 'r': "eg", 'S': "acdfg", 't': "defg", 'U': "bcdef", 'u': "cde", 'y': "bcdfg",
}

const (
	segW   = 11.0 // advance of one digit cell
	segH   = 16.0
	segDot = 3.0
	segCol = 4.0
)

// segPoly returns the outline of one segment inside a 9x16 cell: bars of thickness t with
// 45-degree mitred ends and a small gap g, so adjacent segments meet cleanly at the corners.
func segPoly(name string) string {
	const t, g = 1.7, 0.2
	const left, right = t / 2, 9 - t/2
	const top, mid, bot = t / 2, 8.0, 16 - t/2
	h := func(yc float64) string {
		xl, xr := left+g, right-g
		return fmt.Sprintf("%.2f,%.2f %.2f,%.2f %.2f,%.2f %.2f,%.2f %.2f,%.2f %.2f,%.2f", xl, yc, xl+t/2, yc-t/2, xr-t/2, yc-t/2, xr, yc, xr-t/2, yc+t/2, xl+t/2, yc+t/2)
	}
	v := func(xc, y1, y2 float64) string {
		return fmt.Sprintf("%.2f,%.2f %.2f,%.2f %.2f,%.2f %.2f,%.2f %.2f,%.2f %.2f,%.2f", xc, y1, xc+t/2, y1+t/2, xc+t/2, y2-t/2, xc, y2, xc-t/2, y2-t/2, xc-t/2, y1+t/2)
	}
	switch name {
	case "a":
		return h(top)
	case "g":
		return h(mid)
	case "d":
		return h(bot)
	case "f":
		return v(left, top+g, mid-g)
	case "b":
		return v(right, top+g, mid-g)
	case "e":
		return v(left, mid+g, bot-g)
	}
	return v(right, mid+g, bot-g) // c
}

func segID(r rune) string { return fmt.Sprintf("sg%x", r) }

// segSprite returns the <svg> sprite with all glyph symbols; included once in the layout.
func segSprite() template.HTML {
	var b strings.Builder
	b.WriteString(`<svg width="0" height="0" style="position:absolute" aria-hidden="true" focusable="false"><defs>`)
	for r, on := range segGlyphs {
		fmt.Fprintf(&b, `<symbol id="%s" viewBox="0 0 %.0f %.0f">`, segID(r), segW, segH)
		for _, n := range "abcdefg" {
			cls := "sg-off"
			if strings.ContainsRune(on, n) {
				cls = "sg-on"
			}
			fmt.Fprintf(&b, `<polygon class="%s" points="%s"/>`, cls, segPoly(string(n)))
		}
		b.WriteString(`</symbol>`)
	}
	fmt.Fprintf(&b, `<symbol id="sgdot" viewBox="0 0 %.0f %.0f"><circle class="sg-on" cx="1.5" cy="14.4" r="1.15"/></symbol>`, segDot, segH)
	fmt.Fprintf(&b, `<symbol id="sgcol" viewBox="0 0 %.0f %.0f"><circle class="sg-on" cx="2" cy="5" r="1.15"/><circle class="sg-on" cx="2" cy="11" r="1.15"/></symbol>`, segCol, segH)
	// metal gradients shared by the patchbay jacks and plugs
	b.WriteString(`<radialGradient id="pg-metal" cx="35%" cy="30%" r="80%"><stop offset="0" stop-color="#9a9a9a"/><stop offset=".5" stop-color="#4c4c4c"/><stop offset="1" stop-color="#1b1b1b"/></radialGradient>`)
	b.WriteString(`<linearGradient id="pg-plug" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#a6a6a6"/><stop offset=".45" stop-color="#585858"/><stop offset="1" stop-color="#262626"/></linearGradient>`)
	b.WriteString(`</defs></svg>`)
	return template.HTML(b.String())
}

// seg renders s as a seven-segment readout. Unknown characters render as a blank cell.
func seg(s string) template.HTML {
	var b strings.Builder
	x := 0.0
	var uses strings.Builder
	for _, r := range s {
		switch {
		case r == '.' || r == ',':
			fmt.Fprintf(&uses, `<use href="#sgdot" x="%.1f" width="%.0f" height="%.0f"/>`, x, segDot, segH)
			x += segDot
		case r == ':':
			fmt.Fprintf(&uses, `<use href="#sgcol" x="%.1f" width="%.0f" height="%.0f"/>`, x, segCol, segH)
			x += segCol
		case r == '—' || r == '–' || r == '−':
			fmt.Fprintf(&uses, `<use href="#%s" x="%.1f" width="%.0f" height="%.0f"/>`, segID('-'), x, segW, segH)
			x += segW
		default:
			if _, ok := segGlyphs[r]; !ok {
				x += segW
				continue
			}
			fmt.Fprintf(&uses, `<use href="#%s" x="%.1f" width="%.0f" height="%.0f"/>`, segID(r), x, segW, segH)
			x += segW
		}
	}
	fmt.Fprintf(&b, `<svg class="seg" viewBox="0 0 %.1f %.0f" role="img" aria-label="%s">%s</svg>`, max(x, 1), segH, template.HTMLEscapeString(s), uses.String())
	return template.HTML(b.String())
}
