package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"

	"github.com/google/uuid"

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
// W-code, one idempotent adjustment at a time (S04). Codes are normalized
// (trimmed and upper-cased) and de-duplicated preserving first-seen order,
// so a code pasted twice is adjusted once. An unknown code is skipped with
// reason "Unknown student code"; a known student's error becomes that
// code's skip reason, taken from errs.As so an internal cause never leaks
// past the user-facing sentence the single-student door already shows.
//
// operationID is the caller's durable intent: resubmitting after a lost
// response with the same id resumes only uncommitted targets (committed
// ones report as applied without a second debit), while a new id is a new
// deliberate adjustment. The same id with a different payload (preset
// snapshot or code list) is a conflict and fails the whole call. A missing
// id is refused rather than silently treated as retry-safe.
//
// The preset's points and reason are snapshotted once, upfront: a missing
// preset fails the whole call before any student is touched, and every
// target of this operation is judged against the same snapshot.
func (p *Points) BulkAdjustByPreset(ctx context.Context, presetID int64, wcodes []string, actor domain.User, operationID uuid.UUID) (BulkAdjustResult, error) {
	if operationID == uuid.Nil {
		return BulkAdjustResult{}, errs.FieldValidation("operation_id", "This import needs an operation id so a retry cannot deduct twice. Refresh the page and try again.")
	}
	preset, err := p.presets.ByID(ctx, presetID)
	if err != nil {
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

	opHash := bulkAdjustHash(presetID, preset, ordered, actor.ID)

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
		if _, _, err := p.ledger.AdjustIdempotent(ctx, student.ID, preset.Points, preset.Reason, actor, operationID, opHash); err != nil {
			if errs.As(err).Code == errs.CodeConflict {
				// Same operation id, different payload: never guess
				// which intent this is. Fail whole-call.
				return BulkAdjustResult{}, errs.As(err)
			}
			result.Skipped = append(result.Skipped, BulkAdjustSkip{WCode: code, Reason: errs.As(err).Detail})
			continue
		}
		result.Applied++
	}
	return result, nil
}

// bulkAdjustHash binds an operation id to its exact payload: the preset
// snapshot and the normalized code list it was submitted with.
func bulkAdjustHash(presetID int64, preset store.AdjustmentPreset, codes []string, actorID uuid.UUID) string {
	h := sha256.New()
	h.Write([]byte("preset_adjust|"))
	h.Write([]byte(strconv.FormatInt(presetID, 10)))
	h.Write([]byte("|"))
	h.Write([]byte(strconv.Itoa(int(preset.Points))))
	h.Write([]byte("|"))
	h.Write([]byte(preset.Reason))
	h.Write([]byte("|"))
	h.Write([]byte(actorID.String()))
	h.Write([]byte("|"))
	h.Write([]byte(strings.Join(codes, ",")))
	return hex.EncodeToString(h.Sum(nil))
}
