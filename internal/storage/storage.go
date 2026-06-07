package storage

import (
	"context"
	"database/sql"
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

type Store interface {
	SaveMessage(ctx context.Context, msg *Message) error
	ListMessages(ctx context.Context, from, to time.Time) ([]*Message, error)
	Close() error
}

func New(driver, dsn string) (Store, error) {
	db, err := sql.Open(driver, dsn)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		return nil, err
	}
	s := &sqlStore{db: db}
	if err := s.migrate(); err != nil {
		return nil, err
	}
	return s, nil
}

type sqlStore struct {
	db *sql.DB
}

func (s *sqlStore) migrate() error {
	_, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS messages (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		author_id   TEXT    NOT NULL,
		author_name TEXT    NOT NULL,
		content     TEXT    NOT NULL,
		chat_id     TEXT    NOT NULL,
		msg_type    TEXT    NOT NULL,
		created_at  DATETIME NOT NULL
	)`)
	return err
}

func (s *sqlStore) SaveMessage(ctx context.Context, msg *Message) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO messages (author_id, author_name, content, chat_id, msg_type, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		msg.AuthorID, msg.AuthorName, msg.Content, msg.ChatID, msg.MsgType, msg.CreatedAt,
	)
	return err
}

func (s *sqlStore) ListMessages(ctx context.Context, from, to time.Time) ([]*Message, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, author_id, author_name, content, chat_id, msg_type, created_at
		 FROM messages WHERE created_at >= ? AND created_at < ? ORDER BY created_at`,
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

func (s *sqlStore) Close() error {
	return s.db.Close()
}
