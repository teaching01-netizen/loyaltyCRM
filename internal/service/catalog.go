package service

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// Catalog reads courses, classes and students. It is the read surface the room
// and the search field sit on.
type Catalog struct {
	courses  *store.Courses
	students *store.Students
	now      func() time.Time
}

// NewCatalog wires the catalogue.
func NewCatalog(db *store.Store) *Catalog {
	return &Catalog{
		courses:  store.NewCourses(db.Pool()),
		students: store.NewStudents(db.Pool()),
		now:      time.Now,
	}
}

// CourseView is a course row, with a state the client does not have to compute.
type CourseView struct {
	domain.Course
	CycleState    domain.CycleState
	LiveSessionID *int64
	NextSessionID *int64
}

// CourseList is the list plus how many exist, so the screen can say when it
// showed fewer than it has rather than hiding one silently.
type CourseList struct {
	Courses   []CourseView
	Total     int
	Truncated bool
}

// Courses lists courses matching a search. Admin screens pass includeArchived so
// a coordinator can find and reactivate one; every staff-facing list does not.
func (c *Catalog) Courses(ctx context.Context, query string, limit int, includeArchived ...bool) (CourseList, error) {
	rows, err := c.courses.List(ctx, query, limit, includeArchived...)
	if err != nil {
		return CourseList{}, errs.Internal(err)
	}

	total, err := c.courses.Count(ctx, query, includeArchived...)
	if err != nil {
		return CourseList{}, errs.Internal(err)
	}

	now := c.now()
	out := make([]CourseView, 0, len(rows))
	for _, row := range rows {
		out = append(out, CourseView{
			Course:        row.Course,
			CycleState:    row.Course.StateAt(now),
			LiveSessionID: row.LiveSession,
			NextSessionID: row.NextSession,
		})
	}
	return CourseList{Courses: out, Total: total, Truncated: total > len(out)}, nil
}

// Course is one course with its class list.
type Course struct {
	domain.Course
	CycleState domain.CycleState
	Sessions   []domain.Session
}

// CourseByID loads one course.
func (c *Catalog) CourseByID(ctx context.Context, id int64) (Course, error) {
	course, sessions, err := c.courses.ByID(ctx, id)
	if err != nil {
		if store.IsNotFound(err) {
			return Course{}, errs.NotFound("course")
		}
		return Course{}, errs.Internal(err)
	}
	return Course{
		Course:     course,
		CycleState: course.StateAt(c.now()),
		Sessions:   sessions,
	}, nil
}

// Students searches by W-code, name or nickname. The result always carries the
// W-code, because a mistyped name must not select the wrong student.
func (c *Catalog) Students(ctx context.Context, query string, limit int) ([]domain.Student, error) {
	rows, err := c.students.Search(ctx, query, limit)
	if err != nil {
		return nil, errs.Internal(err)
	}
	return rows, nil
}

// Student loads one student.
func (c *Catalog) Student(ctx context.Context, id uuid.UUID) (domain.Student, error) {
	s, err := c.students.ByID(ctx, id)
	if err != nil {
		if store.IsNotFound(err) {
			return domain.Student{}, errs.NotFound("student")
		}
		return domain.Student{}, errs.Internal(err)
	}
	return s, nil
}
