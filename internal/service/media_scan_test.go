package service

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

type fakeMediaRepo struct{ created int }

func (f *fakeMediaRepo) Create(_ context.Context, data []byte, contentType, filename string, actorID uuid.UUID) (store.Media, error) {
	f.created++
	return store.Media{ID: uuid.New(), Filename: filename, ContentType: contentType, ByteSize: int32(len(data)), UploadedBy: &actorID}, nil
}
func (f *fakeMediaRepo) ByID(context.Context, uuid.UUID) (store.Media, error) {
	return store.Media{}, store.ErrNoRows
}

// 1x1 transparent PNG.
var testPNG = []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4, 0x89, 0x00, 0x00, 0x00, 0x0A, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9C, 0x63, 0x00, 0x01, 0x00, 0x00, 0x05, 0x00, 0x01, 0x0D, 0x0A, 0x2D, 0xB4, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE, 0x42, 0x60, 0x82}

// SEC-006/V5.4.3: configured scanner is fail-closed — infected and scanner-
// error uploads never store; clean uploads store; unconfigured (dev) skips.
func TestMediaUploadScannerGate(t *testing.T) {
	ctx := context.Background()
	actor := domain.User{ID: uuid.New(), IsActive: true}

	clean := NewMediaService(&fakeMediaRepo{}, func(context.Context, []byte) (bool, error) { return false, nil })
	if _, err := clean.Upload(ctx, testPNG, "ok.png", actor); err != nil {
		t.Fatalf("clean upload: %v", err)
	}

	infectedRepo := &fakeMediaRepo{}
	infected := NewMediaService(infectedRepo, func(context.Context, []byte) (bool, error) { return true, nil })
	_, err := infected.Upload(ctx, testPNG, "evil.png", actor)
	if err == nil || errs.As(err).Code != errs.CodeValidation {
		t.Fatalf("infected upload: got %v, want VALIDATION", err)
	}
	if infectedRepo.created != 0 {
		t.Fatal("infected upload was stored")
	}

	brokenRepo := &fakeMediaRepo{}
	broken := NewMediaService(brokenRepo, func(context.Context, []byte) (bool, error) {
		return false, errors.New("scanner exploded")
	})
	_, err = broken.Upload(ctx, testPNG, "ok2.png", actor)
	if err == nil || errs.As(err).Code != errs.CodeUnavailable {
		t.Fatalf("scanner-error upload: got %v, want SERVICE_UNAVAILABLE (fail-closed)", err)
	}
	if brokenRepo.created != 0 {
		t.Fatal("upload stored despite scanner failure")
	}

	unconfigured := NewMediaService(&fakeMediaRepo{}, nil)
	if _, err := unconfigured.Upload(ctx, testPNG, "dev.png", actor); err != nil {
		t.Fatalf("unconfigured (dev) upload: %v", err)
	}
}

func TestMediaScanBeforeParsingAndRejectTrailingPNGData(t *testing.T) {
	repo := &fakeMediaRepo{}
	scanned := false
	s := NewMediaService(repo, func(_ context.Context, data []byte) (bool, error) {
		scanned = true
		return string(data) == "unsafe", nil
	})
	if _, err := s.Upload(context.Background(), []byte("unsafe"), "photo.png", domain.User{}); err == nil || !scanned {
		t.Fatal("non-image payload did not reach scanner")
	}
	if _, err := s.Upload(context.Background(), append(testPNG, 1), "photo.png", domain.User{}); err == nil || repo.created != 0 {
		t.Fatal("accepted appended data")
	}
}
