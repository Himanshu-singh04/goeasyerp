package middleware

import (
	"time"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
)

// testToken is the token of a session that began with a password login at loginAt (zero: now)
func testToken(config JWTConfig, userID, userName, company, language, menu string, loginAt time.Time) (string, error) {
	if loginAt.IsZero() {
		loginAt = time.Now()
	}
	sess := session.NewSession(nil, company, nil)
	sess.SetUser(userID, userName, language, menu)
	sess.SetLoginTime(loginAt)
	return GenerateToken(config, sess, loginAt, SessionCheck{At: time.Now()})
}

// activeWhile is a user check that answers ok() and no Sessions Valid From
func activeWhile(ok func() bool) UserCheck {
	return func(string) (time.Time, bool, bool) { return time.Time{}, true, ok() }
}
