package tables

import (
	"testing"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
)

// A session limited to one company (an API token, an AI agent) never uses its user's SUPER
// role, in its own company or in another: the user's memberships decide only for sessions of
// the user themself
func TestOneCompanySessionIsNeverSuper(t *testing.T) {
	db := newTestDB(t)
	src := ftables.DBSource(db, "", database.DBTypeSQLite)
	addSuper(t, db, "N8N", "beta")
	addSuper(t, db, "N8N", "")
	t.Cleanup(fcodeunits.ClearCurrentContext)

	fcodeunits.SetCurrentContext("N8N", "N8N", "alpha", "en-US")
	fcodeunits.SetCurrentAccess(&session.Session{UserID: "N8N", Company: "alpha", HasRoles: true})
	if !SuperIn(src, "beta") || !SuperInAllCompanies(src) {
		t.Fatal("the user's own session: SUPER in beta and in all companies")
	}
	fcodeunits.SetCurrentAccess(&session.Session{UserID: "N8N", Company: "alpha", HasRoles: true, OneCompany: true})
	for _, company := range []string{"beta", "alpha", ""} {
		if SuperIn(src, company) {
			t.Errorf("a token session of alpha is SUPER in %q", company)
		}
	}
	if SuperInAllCompanies(src) {
		t.Error("a token session is SUPER in all companies")
	}
}
