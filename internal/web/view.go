package web

import (
	"fmt"
	"strconv"
	"strings"
)

type Pager struct {
	Page, Pages, Total, From, To int
	Prev, Next                   string
}

func pager(path string, f Filter, total int) Pager {
	p := Pager{Page: f.Page, Total: total, Pages: (total + f.Limit - 1) / f.Limit}
	if total > 0 {
		p.From = f.offset() + 1
		p.To = min(f.offset()+f.Limit, total)
	}
	if f.Page > 1 {
		p.Prev = href(path, f, "page", strconv.Itoa(f.Page-1))
	}
	if f.Page < p.Pages {
		p.Next = href(path, f, "page", strconv.Itoa(f.Page+1))
	}
	return p
}

// Opt is one detent of a rotary switch or one key of a button bank.
type Opt struct{ Value, Label string }

// opts parses "value:LABEL" pairs, e.g. opts(":NEW", "slow:SLW").
func opts(pairs ...string) []Opt {
	out := make([]Opt, 0, len(pairs))
	for _, p := range pairs {
		v, l, _ := strings.Cut(p, ":")
		out = append(out, Opt{v, l})
	}
	return out
}

func dict(kv ...any) (map[string]any, error) {
	if len(kv)%2 != 0 {
		return nil, fmt.Errorf("dict: odd number of arguments")
	}
	m := make(map[string]any, len(kv)/2)
	for i := 0; i < len(kv); i += 2 {
		k, ok := kv[i].(string)
		if !ok {
			return nil, fmt.Errorf("dict: key %v is not a string", kv[i])
		}
		m[k] = kv[i+1]
	}
	return m, nil
}
