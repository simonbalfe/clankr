package store

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type Room struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	MemberIDs []string `json:"member_ids"`
	CreatedAt int64    `json:"created_at"`
}

type RoomMessage struct {
	ID         int64  `json:"id"`
	RoomID     string `json:"room_id"`
	SenderKind string `json:"sender_kind"`
	SenderID   string `json:"sender_id"`
	SenderName string `json:"sender_name"`
	Content    string `json:"content"`
	CreatedAt  int64  `json:"created_at"`
}

func (s *Store) CreateRoom(ctx context.Context, name string, memberIDs []string) (Room, error) {
	r := Room{
		ID:        uuid.NewString(),
		Name:      name,
		MemberIDs: []string{},
		CreatedAt: time.Now().UnixMilli(),
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Room{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO rooms (id, name, created_at) VALUES (?, ?, ?)`, r.ID, r.Name, r.CreatedAt); err != nil {
		return Room{}, err
	}
	seen := map[string]bool{}
	for _, bid := range memberIDs {
		if bid == "" || seen[bid] {
			continue
		}
		seen[bid] = true
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO room_members (room_id, bot_id, added_at) VALUES (?, ?, ?)`, r.ID, bid, r.CreatedAt); err != nil {
			return Room{}, err
		}
		r.MemberIDs = append(r.MemberIDs, bid)
	}
	if err := tx.Commit(); err != nil {
		return Room{}, err
	}
	return r, nil
}

func (s *Store) listRoomMemberIDs(ctx context.Context, roomID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT bot_id FROM room_members WHERE room_id = ? ORDER BY added_at ASC`, roomID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var bid string
		if err := rows.Scan(&bid); err != nil {
			return nil, err
		}
		out = append(out, bid)
	}
	return out, rows.Err()
}

func (s *Store) GetRoom(ctx context.Context, roomID string) (Room, error) {
	var r Room
	err := s.db.QueryRowContext(ctx, `SELECT id, name, created_at FROM rooms WHERE id = ?`, roomID).Scan(&r.ID, &r.Name, &r.CreatedAt)
	if err != nil {
		return Room{}, err
	}
	members, err := s.listRoomMemberIDs(ctx, r.ID)
	if err != nil {
		return Room{}, err
	}
	r.MemberIDs = members
	return r, nil
}

func (s *Store) ListRooms(ctx context.Context) ([]Room, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, created_at FROM rooms ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Room{}
	for rows.Next() {
		var r Room
		if err := rows.Scan(&r.ID, &r.Name, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		members, err := s.listRoomMemberIDs(ctx, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].MemberIDs = members
	}
	return out, nil
}

func (s *Store) DeleteRoom(ctx context.Context, roomID string) error {
	_, _ = s.db.ExecContext(ctx, `DELETE FROM room_messages WHERE room_id = ?`, roomID)
	_, _ = s.db.ExecContext(ctx, `DELETE FROM room_members WHERE room_id = ?`, roomID)
	_, err := s.db.ExecContext(ctx, `DELETE FROM rooms WHERE id = ?`, roomID)
	return err
}

func (s *Store) AddRoomMember(ctx context.Context, roomID, botID string) (Room, error) {
	if _, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO room_members (room_id, bot_id, added_at) VALUES (?, ?, ?)`, roomID, botID, time.Now().UnixMilli()); err != nil {
		return Room{}, err
	}
	return s.GetRoom(ctx, roomID)
}

func (s *Store) RemoveRoomMember(ctx context.Context, roomID, botID string) (Room, error) {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM room_members WHERE room_id = ? AND bot_id = ?`, roomID, botID); err != nil {
		return Room{}, err
	}
	return s.GetRoom(ctx, roomID)
}

func (s *Store) AppendRoomMessage(ctx context.Context, m RoomMessage) (RoomMessage, error) {
	m.CreatedAt = time.Now().UnixMilli()
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO room_messages (room_id, sender_kind, sender_id, sender_name, content, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		m.RoomID, m.SenderKind, m.SenderID, m.SenderName, m.Content, m.CreatedAt,
	)
	if err != nil {
		return RoomMessage{}, err
	}
	m.ID, _ = res.LastInsertId()
	return m, nil
}

func (s *Store) ListRoomMessages(ctx context.Context, roomID string, limit int) ([]RoomMessage, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, room_id, sender_kind, sender_id, sender_name, content, created_at
		FROM room_messages WHERE room_id = ? ORDER BY id ASC LIMIT ?`, roomID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RoomMessage{}
	for rows.Next() {
		var m RoomMessage
		if err := rows.Scan(&m.ID, &m.RoomID, &m.SenderKind, &m.SenderID, &m.SenderName, &m.Content, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
