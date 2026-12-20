package migrations

import (
	"log"
	"time"

	fmigrations "github.com/hansjlachmann/goeasyerp/backend/foundation/migrations"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
)

func init() {
	Register(&Migration064EndLeftOverAccess{})
}

// Migration064EndLeftOverAccess ends the access left over from users and companies deleted
// before a delete did it: role memberships are deleted, API tokens revoked and AI agents
// deactivated when their user or company does not exist any more. Each one is named in the log.
type Migration064EndLeftOverAccess struct{}

func (m *Migration064EndLeftOverAccess) Version() int {
	return 64
}

func (m *Migration064EndLeftOverAccess) Name() string {
	return "end_left_over_access"
}

func (m *Migration064EndLeftOverAccess) Description() string {
	return "Roles, API tokens and AI agents of deleted users and companies end"
}

// leftOverRevokedBy is the Revoked By of the tokens the migration revokes
const leftOverRevokedBy = "UPGRADE"

// leftOver: the row's user or company does not exist (letter case does not count; a blank
// company means all companies)
const leftOver = `(NOT EXISTS (SELECT 1 FROM "User" u WHERE UPPER(u.user_id) = UPPER(t.user_id))
	OR (COALESCE(t.company, '') <> '' AND NOT EXISTS (SELECT 1 FROM "Company" c WHERE LOWER(c.name) = LOWER(t.company))))`

func (m *Migration064EndLeftOverAccess) Up(ctx *fmigrations.Context) error {
	for _, table := range []string{"User", "Company"} {
		filled, err := m.hasRows(ctx, table)
		if err != nil || !filled {
			return err // a new or incomplete database: nothing can be left over
		}
	}
	now := types.NewDateTimeFromTime(time.Now().Truncate(time.Second))
	steps := []struct {
		table, detail, condition, change string
		args                             []any
	}{
		{"User_Member", "role_id", leftOver, `DELETE FROM "User_Member" AS t WHERE `, nil},
		{"API_Token", "token_id", leftOver + ` AND COALESCE(t.revoked, FALSE) = FALSE`,
			`UPDATE "API_Token" AS t SET revoked = TRUE, revoked_at = $1, revoked_by = $2 WHERE `, []any{now, leftOverRevokedBy}},
		{"AI_Agent", "user_id", leftOver + ` AND COALESCE(t.active, FALSE) = TRUE`,
			`UPDATE "AI_Agent" AS t SET active = FALSE WHERE `, nil},
	}
	for _, step := range steps {
		exists, err := ctx.TableExists(step.table)
		if err != nil {
			return err
		}
		if !exists {
			continue
		}
		err = m.logRows(ctx, step.table, step.detail, step.condition)
		if err != nil {
			return err
		}
		err = ctx.ExecuteSQL(step.change+step.condition, step.args...)
		if err != nil {
			return err
		}
	}
	return nil
}

// hasRows: the table exists and holds a record
func (m *Migration064EndLeftOverAccess) hasRows(ctx *fmigrations.Context, table string) (bool, error) {
	exists, err := ctx.TableExists(table)
	if err != nil || !exists {
		return false, err
	}
	rows, err := ctx.QuerySQL(`SELECT 1 FROM "` + table + `" LIMIT 1`)
	if err != nil {
		return false, err
	}
	defer func() { _ = rows.Close() }()
	filled := rows.Next()
	return filled, rows.Err()
}

// logRows names the rows that end
func (m *Migration064EndLeftOverAccess) logRows(ctx *fmigrations.Context, table, detail, condition string) error {
	rows, err := ctx.QuerySQL(`SELECT t.user_id, t.` + detail + `, COALESCE(t.company, '') FROM "` + table + `" AS t WHERE ` + condition)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var userID, what, company string
		err := rows.Scan(&userID, &what, &company)
		if err != nil {
			return err
		}
		log.Printf("migration 064: %s of user %q ends: %s, company %q (the user or company was deleted)", table, userID, what, company)
	}
	return rows.Err()
}
