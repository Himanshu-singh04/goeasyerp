package handlers

import (
	"database/sql"
	"log"
	"time"

	"github.com/hansjlachmann/goeasyerp/backend/api/middleware"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// NewAPITokens returns what the auth middleware needs to accept API tokens (table 2000000160
// API Token, made by routine 910): the token's row, its user, Last Used At and the address guard
func NewAPITokens(db *sql.DB, dbType database.DBType) *middleware.APITokens {
	return &middleware.APITokens{
		Lookup: func(tokenID string) (middleware.APITokenRow, bool) {
			var token gtables.APIToken
			token.InitWithDBType(db, "", dbType)
			if !token.Get(types.NewCode(tokenID)) {
				return middleware.APITokenRow{}, false
			}
			return middleware.APITokenRow{
				TokenID:   token.Token_id.String(),
				UserID:    token.User_id.String(),
				Company:   token.Company.String(),
				Hash:      token.Token_hash.String(),
				ExpiresAt: token.Expires_at.Time,
				Revoked:   token.Revoked,
			}, true
		},
		User: func(userID string) (middleware.APITokenUser, bool) {
			var user gtables.User
			user.InitWithDBType(db, "", dbType)
			if !user.Get(types.NewCode(userID)) {
				return middleware.APITokenUser{}, false
			}
			var member gtables.UserMember
			member.InitWithDBType(db, "", dbType)
			member.SetRange("user_id", user.User_id)
			member.SetRange("role_id", types.NewCode(session.SuperRole))
			return middleware.APITokenUser{
				UserID:   user.User_id.String(),
				Name:     user.User_name.String(),
				Language: user.Language.String(),
				Menu:     user.Menu.String(),
				Active:   user.Active,
				AIAgent:  user.Kind == gtables.User_Kind.AIAgent,
				Super:    member.FindFirst(),
			}, true
		},
		// one UPDATE of the field (not Modify: no triggers, no change log, no other fields)
		Used: func(tokenID string, at time.Time) {
			_, err := db.Exec(`UPDATE "API_Token" SET last_used_at = $1 WHERE token_id = $2`,
				types.NewDateTimeFromTime(at.Truncate(time.Second)), tokenID)
			if err != nil {
				log.Printf("API token %s: Last Used At not written: %v", tokenID, err)
			}
		},
		Guard: NewAPITokenGuard(),
	}
}
