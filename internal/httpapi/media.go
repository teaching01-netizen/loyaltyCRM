package httpapi

import (
	"io"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/service"
)

// Uploaded course and reward images. Uploads need a staff session (the
// staff group applies session + CSRF) and one of the two catalogue
// permissions; serving is public because both student and staff pages show
// the image with a plain <img> tag, and an image id is an unguessable UUID.

type mediaResponse struct {
	ID          uuid.UUID `json:"id"`
	URL         string    `json:"url"`
	ContentType string    `json:"content_type"`
	ByteSize    int32     `json:"byte_size"`
}

func (s *Server) handleUploadMedia(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	if !user.Can(domain.PermCourse) && !user.Can(domain.PermReward) {
		writeProblem(w, r, errs.Forbidden("Uploading images needs the course or reward permission."))
		return
	}
	data, filename, err := readUpload(w, r, service.MaxMediaBytes)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	row, err := s.media.Upload(r.Context(), data, filename, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, mediaResponse{
		ID: row.ID, URL: service.MediaURL(row.ID),
		ContentType: row.ContentType, ByteSize: row.ByteSize,
	})
}

func (s *Server) handleGetMedia(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(paramOrNotFound(r, "mediaID"))
	if err != nil {
		writeProblem(w, r, errs.NotFound("image"))
		return
	}
	row, err := s.media.Get(r.Context(), id)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	w.Header().Set("Content-Type", row.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(row.Data)))
	// An uploaded asset never changes under its id, so it can be cached
	// forever; a replaced image is a new upload with a new id.
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(row.Data)
}

// readUpload pulls the "file" field of a multipart form, bounded. The body
// limit is the field limit plus multipart overhead; the service re-checks
// the payload size itself, so this is a network guard, not the rule.
func readUpload(w http.ResponseWriter, r *http.Request, maxBytes int64) ([]byte, string, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+(1<<20))
	file, header, err := r.FormFile("file")
	if err != nil {
		return nil, "", errs.FieldValidation("file", "Choose a file to upload.")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return nil, "", errs.Internal(err)
	}
	return data, header.Filename, nil
}
