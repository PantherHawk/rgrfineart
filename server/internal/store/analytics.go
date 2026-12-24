package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/pantherhawk/rgrfineart/server/internal/analytics"
	"github.com/pantherhawk/rgrfineart/server/internal/web"
)

var _ web.Analytics = (*Store)(nil)

// rawDays is how long raw analytics rows are kept (DESIGN §11).
const rawDays = 90

// RecordView stores one page view.
func (s *Store) RecordView(ctx context.Context, v analytics.PageView) error {
	var user any
	if v.UserID != 0 {
		user = v.UserID
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO pageviews (ts, path, visitor, user_id, referrer_host, country, device)
VALUES (?, ?, ?, ?, ?, ?, ?)`, ts(v.TS), v.Path, v.Visitor, user, v.Referrer, v.Country, v.Device)
	return err
}

// RecordMiss stores a search that found nothing. Search-as-you-type sends each
// longer prefix, so a term replaces the same visitor's recent prefixes of it.
func (s *Store) RecordMiss(ctx context.Context, at time.Time, visitor, term string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM search_misses
WHERE visitor = ? AND ts >= ? AND substr(?, 1, length(term)) = term`, visitor, ts(at.Add(-2*time.Minute)), term); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO search_misses (ts, visitor, term) VALUES (?, ?, ?)`, ts(at), visitor, term)
		return err
	})
}

// RecordBot counts a crawler's page view.
func (s *Store) RecordBot(ctx context.Context, at time.Time, path string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO bot_daily (day, path, views) VALUES (?, ?, 1)
ON CONFLICT (day, path) DO UPDATE SET views = views + 1`, at.UTC().Format(time.DateOnly), path)
	return err
}

// MaintainAnalytics rolls finished days up into pageviews_daily, then deletes
// raw rows older than rawDays. It is safe to run any number of times.
func (s *Store) MaintainAnalytics(ctx context.Context, now time.Time) error {
	today := now.UTC().Truncate(24 * time.Hour)
	cutoff := ts(today.AddDate(0, 0, -rawDays))
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO pageviews_daily (day, path, views, visitors)
SELECT substr(ts, 1, 10), path, COUNT(*), COUNT(DISTINCT visitor) FROM pageviews WHERE ts < ? GROUP BY 1, 2`, ts(today)); err != nil {
			return err
		}
		for _, q := range []string{`DELETE FROM pageviews WHERE ts < ?`, `DELETE FROM search_misses WHERE ts < ?`} {
			if _, err := tx.ExecContext(ctx, q, cutoff); err != nil {
				return err
			}
		}
		return nil
	})
}

// AdminAnalytics reports on the last 30 days.
func (s *Store) AdminAnalytics(ctx context.Context, now time.Time) (web.Report, error) {
	var r web.Report
	since := ts(now.UTC().Truncate(24*time.Hour).AddDate(0, 0, -29))
	for _, q := range []struct {
		into *[]web.Stat
		sql  string
	}{
		{&r.Days, `SELECT substr(ts, 1, 10), COUNT(*), COUNT(DISTINCT visitor) FROM pageviews WHERE ts >= ? GROUP BY 1 ORDER BY 1 DESC`},
		{&r.Pages, `SELECT path, COUNT(*), COUNT(DISTINCT visitor) FROM pageviews WHERE ts >= ? GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT 20`},
		{&r.Works, `SELECT a.title, COUNT(*), COUNT(DISTINCT p.visitor) FROM pageviews p
JOIN artworks a ON p.path = '/artworks/' || a.slug WHERE p.ts >= ? GROUP BY a.id ORDER BY 2 DESC, 1 LIMIT 10`},
		// An artist's own page and the pages of their works both count.
		{&r.Artists, `SELECT r.display_name, COUNT(*), COUNT(DISTINCT p.visitor) FROM pageviews p
JOIN artists r ON p.path = '/artists/' || r.slug
  OR p.path IN (SELECT '/artworks/' || a.slug FROM artworks a WHERE a.artist_id = r.id)
WHERE p.ts >= ? GROUP BY r.id ORDER BY 2 DESC, 1 LIMIT 10`},
		{&r.Referrers, `SELECT referrer_host, COUNT(*), COUNT(DISTINCT visitor) FROM pageviews
WHERE ts >= ? AND referrer_host <> '' GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT 10`},
		{&r.Misses, `SELECT term, COUNT(*), COUNT(DISTINCT visitor) FROM search_misses WHERE ts >= ? GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT 20`},
		{&r.Countries, `SELECT country, COUNT(*), COUNT(DISTINCT visitor) FROM pageviews
WHERE ts >= ? AND country <> '' GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT 10`},
		{&r.Devices, `SELECT device, COUNT(*), COUNT(DISTINCT visitor) FROM pageviews
WHERE ts >= ? AND device <> '' GROUP BY 1 ORDER BY 2 DESC, 1`},
	} {
		rows, err := collect(ctx, s.DB, q.sql, func(sc scanner, x *web.Stat) error {
			return sc.Scan(&x.Label, &x.Views, &x.Visitors)
		}, since)
		if err != nil {
			return r, err
		}
		*q.into = append([]web.Stat{}, rows...) // [] rather than null in JSON
	}
	err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(views), 0) FROM bot_daily WHERE day >= ?`, since[:10]).Scan(&r.BotViews)
	return r, err
}
