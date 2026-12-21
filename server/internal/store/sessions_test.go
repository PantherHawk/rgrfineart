package store

import (
	"context"
	"testing"
	"time"

	"github.com/pantherhawk/rgrfineart/server/internal/auth"
	"github.com/pantherhawk/rgrfineart/server/internal/catalog"
	"github.com/pantherhawk/rgrfineart/server/internal/inquiry"
)

func newUser(t *testing.T, s *Store, email string, role catalog.Role) int64 {
	t.Helper()
	id, err := s.UpsertUser(context.Background(), "google", "sub-"+email, email, true, "Test", role)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestSessionLifecycle(t *testing.T) {
	ctx := context.Background()
	s := seeded(t)
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return base }
	uid := newUser(t, s, "ada@example.com", catalog.RoleCollector)

	raw, err := s.CreateSession(ctx, uid, catalog.RoleCollector, "Mozilla", "203.0.113.7")
	if err != nil {
		t.Fatal(err)
	}
	var stored int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM sessions WHERE id_hash = ?`, []byte(raw)).Scan(&stored); err != nil || stored != 0 {
		t.Fatalf("raw token must never be stored (n=%d err=%v)", stored, err)
	}
	sess, err := s.Lookup(ctx, raw)
	if err != nil || sess.UserID != uid || sess.Role != catalog.RoleCollector || sess.CSRF == "" {
		t.Fatalf("lookup: %+v %v", sess, err)
	}
	if !sess.ExpiresAt.Equal(base.Add(auth.CollectorTTL)) {
		t.Errorf("expiry %v", sess.ExpiresAt)
	}

	// Collector sessions slide forward when used later.
	s.Now = func() time.Time { return base.Add(10 * 24 * time.Hour) }
	sess, err = s.Lookup(ctx, raw)
	if err != nil || !sess.ExpiresAt.Equal(base.Add(40*24*time.Hour)) {
		t.Fatalf("sliding expiry: %v %v", sess.ExpiresAt, err)
	}

	// Expired sessions are rejected and removed.
	s.Now = func() time.Time { return base.Add(80 * 24 * time.Hour) }
	if _, err := s.Lookup(ctx, raw); err == nil {
		t.Fatal("expired session accepted")
	}

	// Unknown and empty tokens fail.
	if _, err := s.Lookup(ctx, "nope"); err == nil {
		t.Error("unknown token accepted")
	}
	if _, err := s.Lookup(ctx, ""); err == nil {
		t.Error("empty token accepted")
	}
}

func TestAdminSessionIsAbsoluteAndRoleFollowsUser(t *testing.T) {
	ctx := context.Background()
	s := seeded(t)
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return base }
	uid := newUser(t, s, "owner@example.com", catalog.RoleAdmin)
	raw, err := s.CreateSession(ctx, uid, catalog.RoleAdmin, "", "")
	if err != nil {
		t.Fatal(err)
	}
	s.Now = func() time.Time { return base.Add(time.Hour) }
	sess, err := s.Lookup(ctx, raw)
	if err != nil || !sess.ExpiresAt.Equal(base.Add(auth.AdminTTL)) {
		t.Fatalf("admin expiry must be absolute: %v %v", sess.ExpiresAt, err)
	}
	// Demoting the user takes effect on the live session too.
	if _, err := s.DB.Exec(`UPDATE users SET role = 'collector' WHERE id = ?`, uid); err != nil {
		t.Fatal(err)
	}
	if sess, _ = s.Lookup(ctx, raw); sess.Role != catalog.RoleCollector {
		t.Errorf("role must come from the user row, got %q", sess.Role)
	}
	s.Now = func() time.Time { return base.Add(13 * time.Hour) }
	if _, err := s.Lookup(ctx, raw); err == nil {
		t.Error("admin session outlived 12h")
	}
}

func TestDeleteSessionAndPurge(t *testing.T) {
	ctx := context.Background()
	s := seeded(t)
	uid := newUser(t, s, "ada@example.com", catalog.RoleCollector)
	raw, _ := s.CreateSession(ctx, uid, catalog.RoleCollector, "", "")
	if err := s.DeleteSession(ctx, raw); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Lookup(ctx, raw); err == nil {
		t.Error("deleted session still valid")
	}
	old, _ := s.CreateSession(ctx, uid, catalog.RoleCollector, "", "")
	s.Now = func() time.Time { return time.Now().Add(90 * 24 * time.Hour) }
	n, err := s.PurgeExpiredSessions(ctx)
	if err != nil || n != 1 {
		t.Fatalf("purge: n=%d err=%v", n, err)
	}
	_ = old
}

func TestFavorites(t *testing.T) {
	ctx := context.Background()
	s := seeded(t)
	uid := newUser(t, s, "ada@example.com", catalog.RoleCollector)
	for i := 0; i < 2; i++ { // adding twice is harmless
		if err := s.Add(ctx, uid, "close-quarters"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Add(ctx, uid, "no-such-work"); err == nil {
		t.Error("unknown artwork accepted")
	}
	got, err := s.FavoriteSlugs(ctx, uid)
	if err != nil || len(got) != 1 || got[0] != "close-quarters" {
		t.Fatalf("favorites: %v %v", got, err)
	}
	if err := s.Remove(ctx, uid, "close-quarters"); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(ctx, uid, "close-quarters"); err != nil {
		t.Errorf("removing twice should be fine: %v", err)
	}
	if got, _ = s.FavoriteSlugs(ctx, uid); len(got) != 0 {
		t.Errorf("still saved: %v", got)
	}
}

func TestUserByID(t *testing.T) {
	ctx := context.Background()
	s := seeded(t)
	uid := newUser(t, s, "ada@example.com", catalog.RoleCollector)
	u, err := s.User(ctx, uid)
	if err != nil || u.Email != "ada@example.com" || u.Name != "Test" || u.Role != catalog.RoleCollector {
		t.Fatalf("user: %+v %v", u, err)
	}
	if _, err := s.User(ctx, 9999); err == nil {
		t.Error("missing user must error")
	}
}

func TestInquiriesSaveAndHistory(t *testing.T) {
	ctx := context.Background()
	s := seeded(t)
	uid := newUser(t, s, "ada@example.com", catalog.RoleCollector)
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	title, ok, err := s.ArtworkTitle(ctx, "close-quarters")
	if err != nil || !ok || title != "Close Quarters" {
		t.Fatalf("title: %q %v %v", title, ok, err)
	}
	if _, ok, _ := s.ArtworkTitle(ctx, "nope"); ok {
		t.Error("unknown slug found")
	}

	id, err := s.SaveInquiry(ctx, inquiry.Form{Kind: inquiry.KindPurchase, ArtworkSlug: "close-quarters", Name: "Ada", Email: "ada@example.com", Message: "Still available?", UserID: uid}, at)
	if err != nil || id == 0 {
		t.Fatalf("save: %d %v", id, err)
	}
	if _, err := s.SaveInquiry(ctx, inquiry.Form{Kind: inquiry.KindGeneral, Email: "guest@example.com", Message: "Hello"}, at); err != nil {
		t.Fatal(err) // guest, no artwork, no user
	}
	hist, err := s.InquiryHistory(ctx, uid)
	if err != nil || len(hist) != 1 || hist[0].ArtworkTitle != "Close Quarters" || hist[0].ArtworkSlug != "close-quarters" || hist[0].Kind != "purchase" || !hist[0].CreatedAt.Equal(at) {
		t.Fatalf("history: %+v %v", hist, err)
	}
	var stored string
	if err := s.DB.QueryRow(`SELECT email FROM inquiries WHERE user_id IS NULL`).Scan(&stored); err != nil || stored != "guest@example.com" {
		t.Errorf("guest inquiry: %q %v", stored, err)
	}
}
