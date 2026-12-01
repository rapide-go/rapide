package sanctum

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rapide-go/rapide/database/dialect"
	"github.com/rapide-go/rapide/database/schema"
)

var (
	ErrInvalidToken = errors.New("sanctum: invalid personal access token")
	ErrExpiredToken = errors.New("sanctum: personal access token expired")
)

// AccessToken represents a row in `personal_access_tokens`.
type AccessToken struct {
	ID            int64    `db:"id"`
	UserID        string   `db:"user_id"`
	Name          string   `db:"name"`
	TokenHash     string   `db:"token_hash"`
	AbilitiesJSON string   `db:"abilities"`
	ExpiresAtUnix int64    `db:"expires_at"`
	LastUsedUnix  int64    `db:"last_used_at"`
	CreatedAtUnix int64    `db:"created_at"`
	Abilities     []string `db:"-"`
}

// Can reports whether this token grants ability (or wildcard "*").
func (t *AccessToken) Can(ability string) bool {
	if t == nil {
		return false
	}
	return slices.Contains(t.Abilities, "*") || slices.Contains(t.Abilities, ability)
}

// Manager persists and validates revocable personal access tokens.
type Manager struct {
	db      *sql.DB
	dialect dialect.Dialect
}

// NewManager ensures `personal_access_tokens` exists via database/schema and returns a Manager.
func NewManager(db *sql.DB, d dialect.Dialect) (*Manager, error) {
	if d == nil {
		d = dialect.SQLite{}
	}
	err := schema.NewBuilder(db, d).Create("personal_access_tokens", func(t *schema.Table) {
		t.ID()
		t.String("user_id")
		t.String("name")
		t.String("token_hash").Unique()
		t.Text("abilities")
		t.Integer("expires_at").Default("0")
		t.Integer("last_used_at").Default("0")
		t.Integer("created_at")
	})
	if err != nil {
		return nil, err
	}
	return &Manager{db: db, dialect: d}, nil
}

// CreateToken issues a new personal access token and returns (plainText "id|secret", *AccessToken, error).
func (m *Manager) CreateToken(ctx context.Context, userID, name string, abilities []string, ttl time.Duration) (string, *AccessToken, error) {
	if len(abilities) == 0 {
		abilities = []string{"*"}
	}
	secretBytes := make([]byte, 32)
	if _, err := rand.Read(secretBytes); err != nil {
		return "", nil, err
	}
	secret := hex.EncodeToString(secretBytes)
	abilitiesRaw, err := json.Marshal(abilities)
	if err != nil {
		return "", nil, err
	}

	now := time.Now().UTC()
	var expUnix int64
	if ttl > 0 {
		expUnix = now.Add(ttl).Unix()
	}
	tokHash := hashToken(secret)
	createdAt := now.Unix()

	q := fmt.Sprintf(
		"INSERT INTO personal_access_tokens (user_id, name, token_hash, abilities, expires_at, last_used_at, created_at) VALUES (%s, %s, %s, %s, %s, %s, %s)",
		m.dialect.Placeholder(1), m.dialect.Placeholder(2), m.dialect.Placeholder(3),
		m.dialect.Placeholder(4), m.dialect.Placeholder(5), m.dialect.Placeholder(6), m.dialect.Placeholder(7),
	)
	res, err := m.db.ExecContext(ctx, q, userID, name, tokHash, string(abilitiesRaw), expUnix, int64(0), createdAt)
	if err != nil {
		return "", nil, err
	}
	id, _ := res.LastInsertId()

	tok := &AccessToken{
		ID:            id,
		UserID:        userID,
		Name:          name,
		TokenHash:     tokHash,
		AbilitiesJSON: string(abilitiesRaw),
		ExpiresAtUnix: expUnix,
		CreatedAtUnix: createdAt,
		Abilities:     abilities,
	}
	return fmt.Sprintf("%d|%s", id, secret), tok, nil
}

// Verify validates an `id|secret` or raw `secret` bearer token and updates last_used_at.
func (m *Manager) Verify(ctx context.Context, plainText string) (*AccessToken, error) {
	plainText = strings.TrimSpace(plainText)
	if plainText == "" {
		return nil, ErrInvalidToken
	}

	var idPart int64
	secret := plainText
	if left, right, ok := strings.Cut(plainText, "|"); ok {
		parsedID, err := strconv.ParseInt(left, 10, 64)
		if err != nil {
			return nil, ErrInvalidToken
		}
		idPart = parsedID
		secret = right
	}

	wantHash := hashToken(secret)
	var (
		q   string
		arg any
	)
	if idPart > 0 {
		q = fmt.Sprintf("SELECT id, user_id, name, token_hash, abilities, expires_at, last_used_at, created_at FROM personal_access_tokens WHERE id = %s", m.dialect.Placeholder(1))
		arg = idPart
	} else {
		q = fmt.Sprintf("SELECT id, user_id, name, token_hash, abilities, expires_at, last_used_at, created_at FROM personal_access_tokens WHERE token_hash = %s", m.dialect.Placeholder(1))
		arg = wantHash
	}

	var tok AccessToken
	err := m.db.QueryRowContext(ctx, q, arg).Scan(
		&tok.ID, &tok.UserID, &tok.Name, &tok.TokenHash,
		&tok.AbilitiesJSON, &tok.ExpiresAtUnix, &tok.LastUsedUnix, &tok.CreatedAtUnix,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvalidToken
	}
	if err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare([]byte(tok.TokenHash), []byte(wantHash)) != 1 {
		return nil, ErrInvalidToken
	}

	now := time.Now().UTC().Unix()
	if tok.ExpiresAtUnix > 0 && now > tok.ExpiresAtUnix {
		return nil, ErrExpiredToken
	}
	_ = json.Unmarshal([]byte(tok.AbilitiesJSON), &tok.Abilities)
	tok.LastUsedUnix = now

	upd := fmt.Sprintf("UPDATE personal_access_tokens SET last_used_at = %s WHERE id = %s",
		m.dialect.Placeholder(1), m.dialect.Placeholder(2))
	_, _ = m.db.ExecContext(ctx, upd, now, tok.ID)
	return &tok, nil
}

// Revoke deletes a single personal access token by ID.
func (m *Manager) Revoke(ctx context.Context, tokenID int64) error {
	q := fmt.Sprintf("DELETE FROM personal_access_tokens WHERE id = %s", m.dialect.Placeholder(1))
	_, err := m.db.ExecContext(ctx, q, tokenID)
	return err
}

// RevokeAll deletes every personal access token belonging to userID.
func (m *Manager) RevokeAll(ctx context.Context, userID string) error {
	q := fmt.Sprintf("DELETE FROM personal_access_tokens WHERE user_id = %s", m.dialect.Placeholder(1))
	_, err := m.db.ExecContext(ctx, q, userID)
	return err
}

func hashToken(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}
