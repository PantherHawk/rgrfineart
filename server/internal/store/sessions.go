package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/pantherhawk/rgrfineart/server/internal/auth"
	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
	"github.com/pantherhawk/rgrfineart/server/internal/inquiry"
	"github.com/pantherhawk/rgrfineart/server/internal/web"
)

// User loads an account by id.
func (s *Store) User(ctx context.Context, id int64) (web.User, error) {
	var u web.User
	var verified int
	var role string
	err := s.DB.QueryRowContext(ctx, `SELECT id, email, email_verified, name, role FROM users WHERE id = ?`, id).
		Scan(&u.ID, &u.Email, &verified, &u.Name, &role)
	if errors.Is(err, sql.ErrNoRows) {
		return web.User{}, web.ErrNotFound
	}
	u.EmailVerified, u.Role = verified == 1, catalog.Role(role)
	return u, err
}

// CreateSession stores a new session and returns the raw cookie token. Only
// its SHA-256 hash is stored. ua and ip are kept coarsely for the account
// page and abuse review; the caller passes an already-truncated IP prefix.
func (s *Store) CreateSession(ctx context.Context, userID int64, role catalog.Role, ua, ipPrefix string) (string, error) {
	raw, hash, err := auth.NewSessionToken()
	if err != nil {
		return "", err
	}
	csrf, _, err := auth.NewSessionToken()
	if err != nil {
		return "", err
	}
	now := s.now()
	if len(ua) > 200 {
		ua = ua[:200]
	}
	_, err = s.DB.ExecContext(ctx,
		`INSERT INTO sessions (id_hash, user_id, csrf, created_at, expires_at, ua, ip_prefix) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		hash, userID, csrf, ts(now), ts(now.Add(auth.TTLFor(role))), ua, ipPrefix)
	return raw, err
}

// Lookup resolves a raw cookie token. The role comes from the user row, so a
// demotion applies to live sessions at once. Collector sessions slide.
func (s *Store) Lookup(ctx context.Context, raw string) (auth.Session, error) {
	if raw == "" {
		return auth.Session{}, auth.ErrExpired
	}
	hash := auth.HashToken(raw)
	var sess auth.Session
	var role, created, expires string
	err := s.DB.QueryRowContext(ctx,
		`SELECT s.user_id, u.role, s.csrf, s.created_at, s.expires_at
		   FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.id_hash = ?`, hash).
		Scan(&sess.UserID, &role, &sess.CSRF, &created, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return auth.Session{}, auth.ErrExpired
	}
	if err != nil {
		return auth.Session{}, err
	}
	sess.Role = catalog.Role(role)
	sess.CreatedAt, sess.ExpiresAt = parseTS(created), parseTS(expires)
	if sess.ExpiresAt.IsZero() {
		return auth.Session{}, auth.ErrExpired // unreadable expiry is treated as expired
	}
	now := s.now()
	if sess.Expired(now) {
		_, _ = s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE id_hash = ?`, hash)
		return auth.Session{}, auth.ErrExpired
	}
	// Only sessions issued with the long collector lifetime slide; an admin
	// session keeps its absolute 12 h end even if the user was later demoted.
	if sess.ExpiresAt.Sub(sess.CreatedAt) > auth.AdminTTL {
		if next := sess.Touch(now); next.Sub(sess.ExpiresAt) > time.Hour { // avoid a write per request
			if _, err := s.DB.ExecContext(ctx, `UPDATE sessions SET expires_at = ? WHERE id_hash = ?`, ts(next), hash); err != nil {
				return auth.Session{}, err
			}
			sess.ExpiresAt = next
		}
	}
	return sess, nil
}

// DeleteSession signs a session out.
func (s *Store) DeleteSession(ctx context.Context, raw string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE id_hash = ?`, auth.HashToken(raw))
	return err
}

// PurgeExpiredSessions removes dead rows and returns how many.
func (s *Store) PurgeExpiredSessions(ctx context.Context) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, ts(s.now()))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Add saves an artwork to a collector's favourites (idempotent).
func (s *Store) Add(ctx context.Context, userID int64, slug string) error {
	res, err := s.DB.ExecContext(ctx,
		`INSERT OR IGNORE INTO favorites (user_id, artwork_id, created_at)
		 SELECT ?, id, ? FROM artworks WHERE slug = ? AND status <> 'draft'`, userID, ts(s.now()), slug)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists int
		if err := s.DB.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM favorites f JOIN artworks a ON a.id = f.artwork_id WHERE f.user_id = ? AND a.slug = ?`, userID, slug).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return web.ErrNotFound
		}
	}
	return nil
}

// Remove drops a favourite (idempotent).
func (s *Store) Remove(ctx context.Context, userID int64, slug string) error {
	_, err := s.DB.ExecContext(ctx,
		`DELETE FROM favorites WHERE user_id = ? AND artwork_id = (SELECT id FROM artworks WHERE slug = ?)`, userID, slug)
	return err
}

// FavoriteSlugs lists a collector's saved works, newest first.
func (s *Store) FavoriteSlugs(ctx context.Context, userID int64) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT a.slug FROM favorites f JOIN artworks a ON a.id = f.artwork_id
		  WHERE f.user_id = ? ORDER BY f.created_at DESC, a.id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			return nil, err
		}
		out = append(out, slug)
	}
	return out, rows.Err()
}

// Compile-time check that the store is the account backend the web layer wants.
var (
	_ web.Accounts  = (*Store)(nil)
	_ web.Sessions  = (*Store)(nil)
	_ web.Favorites = (*Store)(nil)
)

// ArtworkTitle looks up a public work's title for the inquiry email.
func (s *Store) ArtworkTitle(ctx context.Context, slug string) (string, bool, error) {
	var title string
	err := s.DB.QueryRowContext(ctx, `SELECT title FROM artworks WHERE slug = ? AND status <> 'draft'`, slug).Scan(&title)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return title, err == nil, err
}

// SaveInquiry stores an inquiry. A signed-in sender's user id is kept so it
// shows in their history; guests are stored with NULL.
func (s *Store) SaveInquiry(ctx context.Context, f inquiry.Form, at time.Time) (int64, error) {
	var artwork, user any
	if f.ArtworkSlug != "" {
		var id int64
		if err := s.DB.QueryRowContext(ctx, `SELECT id FROM artworks WHERE slug = ?`, f.ArtworkSlug).Scan(&id); err != nil {
			return 0, err
		}
		artwork = id
	}
	if f.UserID != 0 {
		user = f.UserID
	}
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO inquiries (artwork_id, user_id, kind, name, email, message, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		artwork, user, string(f.Kind), f.Name, f.Email, f.Message, ts(at))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// InquiryHistory lists a collector's own inquiries, newest first.
func (s *Store) InquiryHistory(ctx context.Context, userID int64) ([]web.InquiryItem, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT i.kind, COALESCE(a.title, ''), COALESCE(a.slug, ''), i.created_at
		   FROM inquiries i LEFT JOIN artworks a ON a.id = i.artwork_id
		  WHERE i.user_id = ? ORDER BY i.created_at DESC, i.id DESC LIMIT 100`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []web.InquiryItem
	for rows.Next() {
		var it web.InquiryItem
		var created string
		if err := rows.Scan(&it.Kind, &it.ArtworkTitle, &it.ArtworkSlug, &created); err != nil {
			return nil, err
		}
		it.CreatedAt = parseTS(created)
		out = append(out, it)
	}
	return out, rows.Err()
}
