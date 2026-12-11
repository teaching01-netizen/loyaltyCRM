package service

import (
	"context"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// BulkAdjustSkip is one W-code a bulk preset application could not move,
// with the sentence the staff member reads next to it.
type BulkAdjustSkip struct {
	WCode  string
	Reason string
}

// BulkAdjustResult is what a bulk preset application did, code by code.
// A partial failure is reported per code rather than rolled back: the
// students who were adjusted stay adjusted, and the rest come back named.
type BulkAdjustResult struct {
	Applied int
	Skipped []BulkAdjustSkip
}

// BulkAdjustByPreset applies one preset to every student named by a
// W-code, one AdjustByPreset at a time. Codes are normalized (trimmed and
// upper-cased) and de-duplicated preserving first-seen order, so a code
// pasted twice is adjusted once. An unknown code is skipped with reason
// "Unknown student code"; a known student's AdjustByPreset error becomes
// that code's skip reason, taken from errs.As so an internal cause never
// leaks past the user-facing sentence the single-student door already
// shows (an unexpected error surfaces as INTERNAL's generic detail).
//
// A missing preset fails the whole call before any student is touched:
// AdjustByPreset looks the preset up per student, so without this upfront
// read a bad preset id would silently skip every row instead of saying
// the preset is gone. The read reuses the same presets.ByID path
// AdjustByPreset itself uses.
func (p *Points) BulkAdjustByPreset(ctx context.Context, presetID int64, wcodes []string, actor domain.User) (BulkAdjustResult, error) {
	if _, err := p.presets.ByID(ctx, presetID); err != nil {
		if store.IsNotFound(err) {
			return BulkAdjustResult{}, errs.NotFound("preset")
		}
		return BulkAdjustResult{}, errs.Internal(err)
	}

	seen := make(map[string]bool, len(wcodes))
	ordered := make([]string, 0, len(wcodes))
	for _, raw := range wcodes {
		code := domain.NormalizeWCode(raw)
		if code == "" || seen[code] {
			continue
		}
		seen[code] = true
		ordered = append(ordered, code)
	}

	result := BulkAdjustResult{Skipped: []BulkAdjustSkip{}}
	for _, code := range ordered {
		student, err := p.students.ByWCode(ctx, code)
		if err != nil {
			if store.IsNotFound(err) {
				result.Skipped = append(result.Skipped, BulkAdjustSkip{WCode: code, Reason: "Unknown student code"})
			} else {
				result.Skipped = append(result.Skipped, BulkAdjustSkip{WCode: code, Reason: errs.As(err).Detail})
			}
			continue
		}
		if _, err := p.AdjustByPreset(ctx, student.ID, presetID, actor); err != nil {
			result.Skipped = append(result.Skipped, BulkAdjustSkip{WCode: code, Reason: errs.As(err).Detail})
			continue
		}
		result.Applied++
	}
	return result, nil
}
