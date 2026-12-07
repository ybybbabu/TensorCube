package sqlite

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	sqlite3 "modernc.org/sqlite"

	"voice-agent-system/internal/auth"
)

// CreateUser 创建认证用户。
func (s *Store) CreateUser(ctx context.Context, account string, passwordHash []byte) (auth.User, error) {
	user := auth.User{
		ID:           ensureID(""),
		Email:        strings.ToLower(strings.TrimSpace(account)),
		PasswordHash: append([]byte(nil), passwordHash...),
		CreatedAt:    time.Now().UTC(),
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO users (id, email, password_hash, created_at) VALUES (?, ?, ?, ?)`,
		user.ID, user.Email, user.PasswordHash, user.CreatedAt.Format(time.RFC3339Nano))
	if err != nil {
		if isUniqueConstraint(err) {
			return auth.User{}, auth.ErrUserExists
		}
		return auth.User{}, err
	}
	return user, nil
}

// FindByEmail 按账号查找认证用户，底层列名保留 email 以兼容现有数据库。
func (s *Store) FindByEmail(ctx context.Context, account string) (auth.User, error) {
	normalizedAccount := strings.ToLower(strings.TrimSpace(account))
	row := s.db.QueryRowContext(ctx, `SELECT id, email, password_hash, created_at FROM users WHERE email = ?`, normalizedAccount)
	var user auth.User
	var createdAt string
	if err := row.Scan(&user.ID, &user.Email, &user.PasswordHash, &createdAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return auth.User{}, auth.ErrInvalidCredentials
		}
		return auth.User{}, err
	}
	parsedCreatedAt, err := time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return auth.User{}, err
	}
	user.CreatedAt = parsedCreatedAt
	return user, nil
}

func (s *Store) GetUserPreferences(ctx context.Context, userID string) (auth.UserPreferences, error) {
	var prefs auth.UserPreferences
	err := s.db.QueryRowContext(ctx, `SELECT theme, language FROM user_preferences WHERE owner_id = ?`, userID).Scan(&prefs.Theme, &prefs.Language)
	if errors.Is(err, sql.ErrNoRows) {
		return auth.UserPreferences{Theme: "blue-purple", Language: "zh-CN"}, nil
	}
	if prefs.Language == "" {
		prefs.Language = "zh-CN"
	}
	return prefs, err
}

func (s *Store) SaveUserPreferences(ctx context.Context, userID string, prefs auth.UserPreferences) error {
	if prefs.Theme == "" {
		prefs.Theme = "blue-purple"
	}
	if prefs.Language == "" {
		prefs.Language = "zh-CN"
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO user_preferences (owner_id, theme, language, updated_at) VALUES (?, ?, ?, ?) ON CONFLICT(owner_id) DO UPDATE SET theme = excluded.theme, language = excluded.language, updated_at = excluded.updated_at`, userID, prefs.Theme, prefs.Language, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

func ensureID(id string) string {
	if id != "" {
		return id
	}
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "id_fallback"
	}
	return "id_" + hex.EncodeToString(b[:])
}

func isUniqueConstraint(err error) bool {
	var sqliteErr *sqlite3.Error
	return errors.As(err, &sqliteErr) && sqliteErr.Code() == 2067
}
