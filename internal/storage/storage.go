package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type Message struct {
	ID         int64
	AuthorID   string
	AuthorName string
	Content    string
	ChatID     string
	MsgType    string
	CreatedAt  time.Time
}

type StoredReport struct {
	ID        int64
	WeekStart time.Time
	WeekEnd   time.Time
	Content   string
	CreatedAt time.Time
}

type StoredUserReport struct {
	ID         int64
	AuthorID   string
	AuthorName string
	WeekStart  time.Time
	WeekEnd    time.Time
	Content    string
	CreatedAt  time.Time
}

type Store interface {
	SaveMessage(ctx context.Context, msg *Message) error
	ListMessages(ctx context.Context, from, to time.Time) ([]*Message, error)
	SaveReport(ctx context.Context, report *StoredReport) error
	ListReports(ctx context.Context, limit int) ([]*StoredReport, error)
	GetReport(ctx context.Context, id int64) (*StoredReport, error)
	SaveUserReport(ctx context.Context, report *StoredUserReport) error
	ListUserReports(ctx context.Context, authorID string, limit int) ([]*StoredUserReport, error)
	ListAllUserReports(ctx context.Context, limit int) ([]*StoredUserReport, error)
	GetUserReport(ctx context.Context, id int64) (*StoredUserReport, error)
	DeleteReport(ctx context.Context, id int64) error
	DeleteUserReport(ctx context.Context, id int64) error
	Close() error
}

// New opens a database and runs migrations.
// driver: "sqlite" (modernc.org/sqlite) | "postgres" (lib/pq)
func New(driver, dsn string) (Store, error) {
	db, err := sql.Open(driver, dsn)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		return nil, err
	}
	s := &sqlStore{db: db, pg: driver == "postgres"}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

type sqlStore struct {
	db *sql.DB
	pg bool // true → Postgres ($1 placeholders, BIGSERIAL, TIMESTAMPTZ)
}

// ph returns the parameter placeholder for position n (1-based).
func (s *sqlStore) ph(n int) string {
	if s.pg {
		return fmt.Sprintf("$%d", n)
	}
	return "?"
}

func (s *sqlStore) migrate() error {
	var pk, ts string
	if s.pg {
		pk = "BIGSERIAL PRIMARY KEY"
		ts = "TIMESTAMPTZ"
	} else {
		pk = "INTEGER PRIMARY KEY AUTOINCREMENT"
		ts = "DATETIME"
	}
	for _, stmt := range []string{
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS messages (
			id          %s,
			author_id   TEXT NOT NULL,
			author_name TEXT NOT NULL,
			content     TEXT NOT NULL,
			chat_id     TEXT NOT NULL,
			msg_type    TEXT NOT NULL,
			created_at  %s NOT NULL
		)`, pk, ts),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS reports (
			id          %s,
			week_start  %s NOT NULL,
			week_end    %s NOT NULL,
			content     TEXT NOT NULL,
			created_at  %s NOT NULL
		)`, pk, ts, ts, ts),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS user_reports (
			id          %s,
			author_id   TEXT NOT NULL,
			author_name TEXT NOT NULL,
			week_start  %s NOT NULL,
			week_end    %s NOT NULL,
			content     TEXT NOT NULL,
			created_at  %s NOT NULL
		)`, pk, ts, ts, ts),
	} {
		if _, err := s.db.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

func (s *sqlStore) SaveMessage(ctx context.Context, msg *Message) error {
	_, err := s.db.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO messages (author_id, author_name, content, chat_id, msg_type, created_at)
		 VALUES (%s, %s, %s, %s, %s, %s)`,
			s.ph(1), s.ph(2), s.ph(3), s.ph(4), s.ph(5), s.ph(6)),
		msg.AuthorID, msg.AuthorName, msg.Content, msg.ChatID, msg.MsgType, msg.CreatedAt,
	)
	return err
}

func (s *sqlStore) ListMessages(ctx context.Context, from, to time.Time) ([]*Message, error) {
	rows, err := s.db.QueryContext(ctx,
		fmt.Sprintf(`SELECT id, author_id, author_name, content, chat_id, msg_type, created_at
		 FROM messages WHERE created_at >= %s AND created_at < %s ORDER BY created_at`,
			s.ph(1), s.ph(2)),
		from, to,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var msgs []*Message
	for rows.Next() {
		m := &Message{}
		if err := rows.Scan(&m.ID, &m.AuthorID, &m.AuthorName, &m.Content, &m.ChatID, &m.MsgType, &m.CreatedAt); err != nil {
			return nil, err
		}
		msgs = append(msgs, m)
	}
	return msgs, rows.Err()
}

func (s *sqlStore) SaveReport(ctx context.Context, report *StoredReport) error {
	_, err := s.db.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO reports (week_start, week_end, content, created_at)
		 VALUES (%s, %s, %s, %s)`,
			s.ph(1), s.ph(2), s.ph(3), s.ph(4)),
		report.WeekStart, report.WeekEnd, report.Content, report.CreatedAt,
	)
	return err
}

func (s *sqlStore) ListReports(ctx context.Context, limit int) ([]*StoredReport, error) {
	rows, err := s.db.QueryContext(ctx,
		fmt.Sprintf(`SELECT id, week_start, week_end, content, created_at
		 FROM reports ORDER BY created_at DESC LIMIT %s`, s.ph(1)),
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var reports []*StoredReport
	for rows.Next() {
		r := &StoredReport{}
		if err := rows.Scan(&r.ID, &r.WeekStart, &r.WeekEnd, &r.Content, &r.CreatedAt); err != nil {
			return nil, err
		}
		reports = append(reports, r)
	}
	return reports, rows.Err()
}

func (s *sqlStore) GetReport(ctx context.Context, id int64) (*StoredReport, error) {
	r := &StoredReport{}
	err := s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT id, week_start, week_end, content, created_at FROM reports WHERE id = %s`, s.ph(1)),
		id,
	).Scan(&r.ID, &r.WeekStart, &r.WeekEnd, &r.Content, &r.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r, nil
}

func (s *sqlStore) SaveUserReport(ctx context.Context, report *StoredUserReport) error {
	_, err := s.db.ExecContext(ctx,
		fmt.Sprintf(`INSERT INTO user_reports (author_id, author_name, week_start, week_end, content, created_at)
		 VALUES (%s, %s, %s, %s, %s, %s)`,
			s.ph(1), s.ph(2), s.ph(3), s.ph(4), s.ph(5), s.ph(6)),
		report.AuthorID, report.AuthorName, report.WeekStart, report.WeekEnd, report.Content, report.CreatedAt,
	)
	return err
}

func (s *sqlStore) ListUserReports(ctx context.Context, authorID string, limit int) ([]*StoredUserReport, error) {
	rows, err := s.db.QueryContext(ctx,
		fmt.Sprintf(`SELECT id, author_id, author_name, week_start, week_end, content, created_at
		 FROM user_reports WHERE author_id = %s ORDER BY created_at DESC LIMIT %s`,
			s.ph(1), s.ph(2)),
		authorID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var reports []*StoredUserReport
	for rows.Next() {
		r := &StoredUserReport{}
		if err := rows.Scan(&r.ID, &r.AuthorID, &r.AuthorName, &r.WeekStart, &r.WeekEnd, &r.Content, &r.CreatedAt); err != nil {
			return nil, err
		}
		reports = append(reports, r)
	}
	return reports, rows.Err()
}

func (s *sqlStore) ListAllUserReports(ctx context.Context, limit int) ([]*StoredUserReport, error) {
	rows, err := s.db.QueryContext(ctx,
		fmt.Sprintf(`SELECT id, author_id, author_name, week_start, week_end, content, created_at
		 FROM user_reports ORDER BY created_at DESC LIMIT %s`, s.ph(1)),
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var reports []*StoredUserReport
	for rows.Next() {
		r := &StoredUserReport{}
		if err := rows.Scan(&r.ID, &r.AuthorID, &r.AuthorName, &r.WeekStart, &r.WeekEnd, &r.Content, &r.CreatedAt); err != nil {
			return nil, err
		}
		reports = append(reports, r)
	}
	return reports, rows.Err()
}

func (s *sqlStore) GetUserReport(ctx context.Context, id int64) (*StoredUserReport, error) {
	r := &StoredUserReport{}
	err := s.db.QueryRowContext(ctx,
		fmt.Sprintf(`SELECT id, author_id, author_name, week_start, week_end, content, created_at
		 FROM user_reports WHERE id = %s`, s.ph(1)),
		id,
	).Scan(&r.ID, &r.AuthorID, &r.AuthorName, &r.WeekStart, &r.WeekEnd, &r.Content, &r.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r, nil
}

func (s *sqlStore) DeleteReport(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx,
		fmt.Sprintf(`DELETE FROM reports WHERE id = %s`, s.ph(1)), id)
	return err
}

func (s *sqlStore) DeleteUserReport(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx,
		fmt.Sprintf(`DELETE FROM user_reports WHERE id = %s`, s.ph(1)), id)
	return err
}

func (s *sqlStore) Close() error {
	return s.db.Close()
}
