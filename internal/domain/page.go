package domain

// Page requests a numbered page. The repository fills Total before applying the limit.
type Page struct {
	Number int
	Total  int
}

func (p *Page) Offset(limit int) int64 {
	if p == nil || p.Number < 2 {
		return 0
	}
	return int64(p.Number-1) * int64(limit)
}
