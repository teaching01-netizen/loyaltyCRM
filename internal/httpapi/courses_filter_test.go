package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/warwick/checkin/internal/config"
	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/service"
)

// recordingCatalog captures the CourseFilter handleCourses builds, so the
// status/from/to parsing is pinned without a database.
type recordingCatalog struct {
	got service.CourseFilter
}

func (f *recordingCatalog) Courses(ctx context.Context, query string, limit int, includeArchived ...bool) (service.CourseList, error) {
	return service.CourseList{}, nil
}

func (f *recordingCatalog) CoursesFiltered(ctx context.Context, filter service.CourseFilter) (service.CourseList, error) {
	f.got = filter
	return service.CourseList{}, nil
}

func (f *recordingCatalog) CourseByID(ctx context.Context, id int64) (service.Course, error) {
	return service.Course{}, nil
}

func (f *recordingCatalog) Students(ctx context.Context, query string, limit int, page *domain.Page) ([]domain.Student, error) {
	return nil, nil
}

func coursesFilterServer(t *testing.T, fake *recordingCatalog) *Server {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Bangkok")
	if err != nil {
		t.Fatal(err)
	}
	return &Server{
		Config:  &config.Config{Env: "dev", BangkokLocation: loc},
		Log:     slog.Default(),
		Catalog: fake,
	}
}

func TestHandleCoursesParsesFilters(t *testing.T) {
	fake := &recordingCatalog{}
	srv := coursesFilterServer(t, fake)
	req := httptest.NewRequest(http.MethodGet, "/courses?status=inactive&from=2026-01-05&to=2026-02-01&q=iat&limit=7&include_archived=true", nil)
	rec := httptest.NewRecorder()
	srv.handleCourses(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", rec.Code, rec.Body.String())
	}
	if fake.got.Status == nil || *fake.got.Status {
		t.Fatalf("Status = %v, want ptr(false)", fake.got.Status)
	}
	if fake.got.From == nil || fake.got.From.Format("2006-01-02 15:04") != "2026-01-05 00:00" {
		t.Fatalf("From = %v, want 2026-01-05 Bangkok midnight", fake.got.From)
	}
	if fake.got.To == nil || fake.got.To.Format("2006-01-02") != "2026-02-01" {
		t.Fatalf("To = %v, want 2026-02-01", fake.got.To)
	}
	if fake.got.Query != "iat" || fake.got.Limit != 7 || !fake.got.IncludeArchived {
		t.Fatalf("filter = %+v, want q/limit/include_archived threaded through", fake.got)
	}
}

func TestHandleCoursesRejectsBadFilters(t *testing.T) {
	srv := coursesFilterServer(t, &recordingCatalog{})
	for _, target := range []string{"/courses?status=paused", "/courses?from=2026-13-01", "/courses?to=yesterday"} {
		rec := httptest.NewRecorder()
		srv.handleCourses(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: status = %d, want 422; body %s", target, rec.Code, rec.Body.String())
		}
	}
}
