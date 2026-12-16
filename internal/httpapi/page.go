package httpapi

import (
	"net/http"
	"strconv"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
)

func requestedPage(w http.ResponseWriter, r *http.Request) (*domain.Page, bool) {
	q := r.URL.Query()
	if !q.Has("page") {
		return nil, true
	}
	n, err := strconv.ParseUint(q.Get("page"), 10, 31)
	if err != nil || n == 0 || q.Has("after") {
		writeProblem(w, r, errs.FieldValidation("page", "Use a positive page number without a cursor."))
		return nil, false
	}
	return &domain.Page{Number: int(n)}, true
}

func pageTotal(p *domain.Page) *int {
	if p == nil {
		return nil
	}
	return &p.Total
}
