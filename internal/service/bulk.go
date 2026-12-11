package service

import (
	"github.com/warwick/checkin/internal/errs"
)

// BulkFailure is one row a bulk action could not move. The code is the same
// machine code the single-row routes return, so the client branches once.
type BulkFailure struct {
	ID     string `json:"id"`
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

// BulkResult is what a bulk action did, row by row. A partial failure is
// reported per row rather than rolled back as a whole: the rows that moved stay
// moved, and the rest come back with a sentence under them.
type BulkResult struct {
	Done   []string
	Failed []BulkFailure
}

// NewBulkResult sizes both halves for a batch of n, so a loop over a page
// allocates once rather than on every row.
func NewBulkResult(n int) BulkResult {
	return BulkResult{Done: make([]string, 0, n), Failed: make([]BulkFailure, 0)}
}

// Add records one row's outcome. A nil error is the row that moved; anything
// else is turned into the code and the sentence the client shows under it.
func (r *BulkResult) Add(id string, err error) {
	if err == nil {
		r.Done = append(r.Done, id)
		return
	}
	e := errs.As(err)
	r.Failed = append(r.Failed, BulkFailure{ID: id, Code: string(e.Code), Detail: e.Detail})
}

// AddFailure records a row whose failure has no single-error constructor, such
// as a redemption that is no longer awaiting delivery.
func (r *BulkResult) AddFailure(id, code, detail string) {
	r.Failed = append(r.Failed, BulkFailure{ID: id, Code: code, Detail: detail})
}
