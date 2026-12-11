package store

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Media is one uploaded image stored in the database, so the single binary
// needs no second storage service. Course and reward images are display
// assets, not private records: they are served by id at a public URL.
type Media struct {
	ID          uuid.UUID
	Data        []byte
	ContentType string
	Filename    string
	ByteSize    int32
	UploadedBy  *uuid.UUID
	CreatedAt   time.Time
}

// MediaStore reads and writes uploaded images.
type MediaStore struct{ db Querier }

func NewMediaStore(db Querier) *MediaStore { return &MediaStore{db: db} }

// Create stores the bytes and returns the row with its new id.
func (r *MediaStore) Create(ctx context.Context, data []byte, contentType, filename string, actorID uuid.UUID) (Media, error) {
	var m Media
	err := r.db.QueryRow(ctx, `
		insert into media_assets (data, content_type, filename, byte_size, uploaded_by)
		values ($1, $2, $3, $4, $5)
		returning id, content_type, filename, byte_size, uploaded_by, created_at`,
		data, contentType, filename, len(data), actorID).
		Scan(&m.ID, &m.ContentType, &m.Filename, &m.ByteSize, &m.UploadedBy, &m.CreatedAt)
	m.Data = data
	return m, err
}

// ByID loads one asset with its bytes.
func (r *MediaStore) ByID(ctx context.Context, id uuid.UUID) (Media, error) {
	var m Media
	err := r.db.QueryRow(ctx, `
		select id, data, content_type, filename, byte_size, uploaded_by, created_at
		from media_assets where id = $1`, id).
		Scan(&m.ID, &m.Data, &m.ContentType, &m.Filename, &m.ByteSize, &m.UploadedBy, &m.CreatedAt)
	return m, err
}

// DeleteOrphans removes uploads that nothing references and that are older
// than before. Uploads are created before the course/reward form that
// references them is saved (or abandoned when the form is), so orphans are
// expected; the age cutoff is what makes deleting them safe. References
// are the media URLs courses, rewards and student avatars carry.
func (r *MediaStore) DeleteOrphans(ctx context.Context, before time.Time) (int64, error) {
	const mediaRef = "/api/v1/media/([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})"
	tag, err := r.db.Exec(ctx, `
		delete from media_assets m
		where m.created_at < $1
		  and not exists (
			select 1 from (
				select substring(image_url from '`+mediaRef+`') as ref from courses where image_url is not null
				union all
				select substring(image_url from '`+mediaRef+`') as ref from rewards where image_url is not null
				union all
				select substring(avatar_url from '`+mediaRef+`') as ref from students where avatar_url is not null
			) refs
			where refs.ref is not null and refs.ref::uuid = m.id
		  )`, before)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
