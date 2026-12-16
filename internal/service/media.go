package service

import (
	"bufio"
	"bytes"
	"context"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// MaxMediaBytes bounds one upload. A course or reward image is a display
// asset; five megabytes is generous for a photograph at web size and keeps
// a mistaken upload from bloating the database in one click.
const MaxMediaBytes = 5 << 20

// MediaService stores and serves uploaded images. Bytes live in Postgres
// (media_assets), so the one-binary deployment needs no object store; the
// URL a course or reward carries is simply /api/v1/media/{id}.
// mediaRepo is the consumer interface for MediaService: exactly the media
// repository methods it calls, copied from the store repository.
type mediaRepo interface {
	Create(ctx context.Context, data []byte, contentType, filename string, actorID uuid.UUID) (store.Media, error)
	ByID(ctx context.Context, id uuid.UUID) (store.Media, error)
}

// MediaScanner reports whether data is infected. A nil scanner means
// scanning is not configured (dev only — config requires it outside dev).
// When configured it is fail-closed: scanner errors refuse the upload.
type MediaScanner func(ctx context.Context, data []byte) (infected bool, err error)

type MediaService struct {
	media mediaRepo
	scan  MediaScanner
}

func NewMediaService(media mediaRepo, scan MediaScanner) *MediaService {
	return &MediaService{media: media, scan: scan}
}

// MediaView is one uploaded image as the upload and serving doors use it.
// The service owns this shape; the store row (with its bytes) stays in the
// store and is mapped at this boundary.
type MediaView struct {
	ID          uuid.UUID
	Data        []byte
	ContentType string
	Filename    string
	ByteSize    int32
	UploadedBy  *uuid.UUID
	CreatedAt   time.Time
}

func mediaView(r store.Media) MediaView {
	return MediaView{
		ID: r.ID, Data: r.Data, ContentType: r.ContentType, Filename: r.Filename,
		ByteSize: r.ByteSize, UploadedBy: r.UploadedBy, CreatedAt: r.CreatedAt,
	}
}

// Upload validates and stores one image. Only PNG and JPEG are accepted,
// and the whole image must decode -- a header-only sniff (DecodeConfig)
// happily stores truncated or corrupt files that every <img> then fails
// to render. Anything else is refused with the field named, never stored.
func (s *MediaService) Upload(ctx context.Context, data []byte, filename string, actor domain.User) (MediaView, error) {
	if len(data) == 0 {
		return MediaView{}, errs.FieldValidation("file", "Choose an image file.")
	}
	if len(data) > MaxMediaBytes {
		return MediaView{}, errs.FieldValidation("file", "That image is larger than 5 MB. Resize it and try again.")
	}
	// SEC-006/V5.4.3: antivirus verdict before storage when configured.
	// Infected uploads are refused with the field named; a scanner failure
	// is fail-closed (nothing stores unchecked).
	if s.scan != nil {
		infected, serr := s.scan(ctx, data)
		if serr != nil {
			return MediaView{}, errs.ServiceUnavailable("Image virus check unavailable. Try again later.")
		}
		if infected {
			return MediaView{}, errs.FieldValidation("file", "That file failed the virus check.")
		}
	}
	contentType, err := sniffImage(data)
	if err != nil {
		return MediaView{}, err
	}
	name := path.Base(strings.TrimSpace(filename))
	if len(name) > 120 {
		name = name[len(name)-120:]
	}
	row, err := s.media.Create(ctx, data, contentType, name, actor.ID)
	if err != nil {
		return MediaView{}, errs.Internal(err)
	}
	return mediaView(row), nil
}

// Get loads one asset for serving.
func (s *MediaService) Get(ctx context.Context, id uuid.UUID) (MediaView, error) {
	row, err := s.media.ByID(ctx, id)
	if err != nil {
		if store.IsNotFound(err) {
			return MediaView{}, errs.NotFound("image")
		}
		return MediaView{}, errs.Internal(err)
	}
	return mediaView(row), nil
}

// URL is where a course or reward points its image_url after an upload.
func MediaURL(id uuid.UUID) string {
	return "/api/v1/media/" + id.String()
}

func sniffImage(data []byte) (string, error) {
	source := bytes.NewReader(data)
	reader := bufio.NewReader(source)
	_, format, err := image.Decode(reader)
	if err != nil {
		return "", errs.FieldValidation("file", "That file is not a PNG or JPEG image.")
	}
	switch format {
	case "png":
		// Decoding stops at IEND. A scanner may ignore an appended payload.
		if reader.Buffered()+source.Len() != 0 {
			return "", errs.FieldValidation("file", "Unexpected data after the PNG image.")
		}
		return "image/png", nil
	case "jpeg":
		return "image/jpeg", nil
	default:
		return "", errs.FieldValidation("file", "Use a PNG or JPEG image.")
	}
}
