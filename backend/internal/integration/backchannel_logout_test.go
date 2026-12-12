package integration

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"clims-backend/internal/database"
	"clims-backend/internal/features/audit"
	"clims-backend/internal/features/users"
)

func TestBackchannelLogoutRepository(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to a PostgreSQL instance with CREATE DATABASE permission")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := fmt.Sprintf("clims_backchannel_test_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, `CREATE DATABASE `+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(ctx, `DROP DATABASE `+name+` WITH (FORCE)`); err != nil {
			t.Error(err)
		}
	})
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	if err = database.RunMigrations(u.String()); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	repo := users.NewRepository(pool, audit.NewService(pool))

	var roleID string
	if err = pool.QueryRow(ctx, `SELECT id::text FROM roles ORDER BY id LIMIT 1`).Scan(&roleID); err != nil {
		t.Fatal(err)
	}
	const issuer = "https://sso.example.org/realms/MoH"
	link := func(username, subject string) string {
		t.Helper()
		id, err := repo.CreateUserWithRoles(ctx, users.AccountInput{Username: username, Email: username + "@example.org"}, "x", []string{roleID})
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.LinkOIDCIdentity(ctx, uuid.MustParse(id), issuer, subject); err != nil {
			t.Fatal(err)
		}
		return id
	}
	first, second := link("bcl-first", "sub-first"), link("bcl-second", "sub-second")
	signIn := func(subject, sid string) string {
		t.Helper()
		issued := time.Unix(time.Now().Unix()+1, 0)
		session, err := repo.CreateOIDCSession(ctx, issuer, subject, &issued, "ua", "", sid)
		if err != nil {
			t.Fatal(err)
		}
		return session.ID
	}
	a, b, c := signIn("sub-first", "kc-1"), signIn("sub-first", "kc-1"), signIn("sub-first", "kc-2")
	d := signIn("sub-second", "kc-1") // another person's row with the same sid
	probe := signIn("sub-first", "")
	live := func(id string) bool {
		t.Helper()
		var ok bool
		if err := pool.QueryRow(ctx, `SELECT revoked_at IS NULL FROM user_sessions WHERE id = $1`, id).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	expect := func(want map[string]bool) {
		t.Helper()
		for id, wantLive := range want {
			if got := live(id); got != wantLive {
				t.Errorf("session %s live = %v, want %v", id, got, wantLive)
			}
		}
	}
	var stored *string
	if err := pool.QueryRow(ctx, `SELECT oidc_sid FROM user_sessions WHERE id = $1`, probe).Scan(&stored); err != nil || stored != nil {
		t.Fatalf("a session without a sid stored %v (%v), want NULL", stored, err)
	}

	n, err := repo.RevokeBackchannelLogout(ctx, issuer, "sub-first", "kc-1")
	if err != nil || n != 2 {
		t.Fatalf("sid logout ended %d (%v), want 2", n, err)
	}
	expect(map[string]bool{a: false, b: false, c: true, d: true, probe: true})
	var audits int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'user.sessions_revoked'
		AND target_id = $1 AND details->>'source' = 'backchannel_logout'`, first).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("%d back-channel audit entries (%v), want 1", audits, err)
	}

	if n, err := repo.RevokeBackchannelLogout(ctx, issuer, "unlinked", "kc-2"); err != nil || n != 0 {
		t.Fatalf("unlinked subject ended %d (%v), want 0", n, err)
	}
	if n, err := repo.RevokeBackchannelLogout(ctx, issuer, "", "kc-2"); err != nil || n != 1 {
		t.Fatalf("sid-only logout ended %d (%v), want 1", n, err)
	}
	expect(map[string]bool{c: false, probe: true})

	if _, err := repo.RevokeBackchannelLogout(ctx, issuer, "sub-second", ""); err != nil {
		t.Fatal(err)
	}
	expect(map[string]bool{d: false, probe: true})
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'user.sessions_revoked'
		AND target_id = $1 AND details->>'source' = 'backchannel_logout'`, second).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("%d sub-only audit entries (%v), want 1", audits, err)
	}
	if _, err := repo.RevokeBackchannelLogout(ctx, issuer, "", ""); err == nil {
		t.Fatal("a logout naming nothing was accepted")
	}
}
