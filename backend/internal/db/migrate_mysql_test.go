package db_test

import (
	"os"
	"path/filepath"
	"testing"

	"familyjournal/backend/internal/db"
	"familyjournal/backend/internal/testdb"
)

// TestFamilyMigrationKeepsLegacyData runs the migrations up to 008, adds data in the
// old shape, then runs the rest and checks that the data moved into one family.
func TestFamilyMigrationKeepsLegacyData(t *testing.T) {
	conn := testdb.Empty(t)

	legacyDir := t.TempDir()
	entries, err := os.ReadDir(testdb.MigrationsDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() >= "009" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(testdb.MigrationsDir(), e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(legacyDir, e.Name()), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.RunMigrations(conn, legacyDir); err != nil {
		t.Fatalf("legacy migrations: %v", err)
	}

	seed := []string{
		`INSERT INTO users (id, email, password_hash, role, active, created_at, updated_at) VALUES
			(1, 'a@example.com', 'x', 'user', 1, NOW(), NOW()),
			(2, 'b@example.com', 'x', 'admin', 1, NOW(), NOW()),
			(3, 'c@example.com', 'x', 'admin', 1, NOW(), NOW())`,
		`INSERT INTO persons (id, name, created_by_user_id, created_at, updated_at) VALUES
			(1, 'Lena', 1, NOW(), NOW()), (2, 'Lena', 2, NOW(), NOW()), (3, 'Max', 2, NOW(), NOW()), (4, 'Lena', 3, NOW(), NOW())`,
		`INSERT INTO posts (id, user_id, date, text, created_at, updated_at) VALUES
			(1, 1, NOW(), 'one @Lena', NOW(), NOW()), (2, 2, NOW(), 'two @Lena @Max', NOW(), NOW()), (3, 2, NOW(), 'three', NOW(), NOW())`,
		`INSERT INTO mentions (post_id, person_id) VALUES (1, 1), (2, 2), (2, 3), (2, 4), (3, 1), (3, 2), (3, 4)`,
		`INSERT INTO hashtags (id, name, name_lower, created_at) VALUES (1, 'arzt', 'arzt', NOW()), (2, 'Spiel', 'spiel', NOW())`,
	}
	for _, s := range seed {
		if _, err := conn.Exec(s); err != nil {
			t.Fatalf("seed %q: %v", s, err)
		}
	}

	if err := db.RunMigrations(conn, testdb.MigrationsDir()); err != nil {
		t.Fatalf("new migrations: %v", err)
	}

	var families int
	mustGet(t, conn.Get(&families, `SELECT COUNT(*) FROM families`))
	if families != 1 {
		t.Fatalf("families = %d, want 1", families)
	}
	var roles []struct {
		UserID int64  `db:"user_id"`
		Role   string `db:"role"`
	}
	mustGet(t, conn.Select(&roles, `SELECT user_id, role FROM family_members ORDER BY user_id`))
	want := map[int64]string{1: "caregiver", 2: "owner", 3: "parent"}
	for _, r := range roles {
		if want[r.UserID] != r.Role {
			t.Fatalf("user %d role = %s, want %s", r.UserID, r.Role, want[r.UserID])
		}
	}
	var persons int
	mustGet(t, conn.Get(&persons, `SELECT COUNT(*) FROM persons WHERE name = 'Lena'`))
	if persons != 1 {
		t.Fatalf("Lena rows = %d, want 1 after merge", persons)
	}
	var mentions int
	mustGet(t, conn.Get(&mentions, `SELECT COUNT(*) FROM mentions WHERE post_id = 3`))
	if mentions != 1 {
		t.Fatalf("post 3 mentions = %d, want 1 after merge", mentions)
	}
	mustGet(t, conn.Get(&mentions, `SELECT COUNT(*) FROM mentions WHERE post_id = 2`))
	if mentions != 2 {
		t.Fatalf("post 2 mentions = %d, want 2 after merge", mentions)
	}
	var tags int
	mustGet(t, conn.Get(&tags, `SELECT COUNT(*) FROM hashtags`))
	// 2 legacy tags; 'arzt' collides with the default 'Arzt', so 11 defaults are added.
	if tags != 13 {
		t.Fatalf("hashtags = %d, want 13", tags)
	}
}

func mustGet(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
