package middleware

import (
	"sync"
	"time"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
)

// CachedSession wraps a session with expiry info
type CachedSession struct {
	Session   *session.Session
	ExpiresAt time.Time
	Check     SessionCheck
}

// SessionCheck is what a session's check was based on: taken before the user and the
// permissions are read (StartCheck, Check), so a change made while they are read makes the
// session stale — never the other way round, old rights kept as newly checked.
type SessionCheck struct {
	At        time.Time // when the check began
	Version   int64     // session.SecurityVersion() then
	ValidFrom time.Time // the user's Sessions Valid From: a token issued earlier is refused
}

// IssueTime is the issue time of a token given after the check: when the check began — a
// revocation after that refuses the token — but not before the user's Sessions Valid From,
// which is up to a second ahead (tables.EndSessionsNow)
func (check SessionCheck) IssueTime() time.Time {
	if check.At.Before(check.ValidFrom) {
		return check.ValidFrom
	}
	return check.At
}

// cacheKey: a user's session in a company; the requests of API tokens have their own (no
// Sessions Valid From was read for them)
type cacheKey struct {
	userID, company string
	apiToken        bool
}

// RevalidateAfter: a cached session's user and permissions are read again after this long, so
// a removed role, a deactivated user or a log out elsewhere (another server too) takes effect
// within it; a change on this server takes effect at once (session.SecurityChanged)
var RevalidateAfter = 30 * time.Second

// stale reports whether the session must be checked again before it is used
func (e *CachedSession) stale() bool {
	return time.Since(e.Check.At) > RevalidateAfter || e.Check.Version != session.SecurityVersion()
}

// accepts reports whether a token issued at issuedAt may use the session: the session is
// shared by all the user's tokens, so each one is compared with Sessions Valid From
func (e *CachedSession) accepts(issuedAt time.Time) bool {
	return !issuedAt.Before(e.Check.ValidFrom)
}

// UserCheck reads whether the user exists and is active (ok), from when the user's tokens are
// good (Sessions Valid From, whole seconds; zero: all), and whether the user may work in a
// browser (not an API Only or AI agent user)
type UserCheck func(userID string) (validFrom time.Time, browser, ok bool)

// SessionCache is a thread-safe in-memory cache for sessions
type SessionCache struct {
	mu        sync.RWMutex
	entries   map[cacheKey]*CachedSession
	stop      chan struct{}
	userCheck UserCheck
}

// SetUserCheck sets how a token's user is checked (nil: not checked — tests)
func (sc *SessionCache) SetUserCheck(check UserCheck) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	sc.userCheck = check
}

// StartCheck begins a check: call it before the user and the permissions are read
func (sc *SessionCache) StartCheck() SessionCheck {
	return SessionCheck{At: time.Now(), Version: session.SecurityVersion()}
}

// Check reads the user and reports whether a browser token of the user issued at issuedAt is
// still good (without a user check — tests — every token is). Read the permissions after it.
func (sc *SessionCache) Check(userID string, issuedAt time.Time) (SessionCheck, bool) {
	sc.mu.RLock()
	userCheck := sc.userCheck
	sc.mu.RUnlock()
	check := sc.StartCheck()
	if userCheck == nil {
		return check, true
	}
	validFrom, browser, ok := userCheck(userID)
	check.ValidFrom = validFrom
	return check, ok && browser && !issuedAt.Before(validFrom)
}

// active reports whether the user exists and is active (an AI agent's session has no token)
func (sc *SessionCache) active(userID string) bool {
	sc.mu.RLock()
	userCheck := sc.userCheck
	sc.mu.RUnlock()
	if userCheck == nil {
		return true
	}
	_, _, ok := userCheck(userID)
	return ok
}

// entry returns a cached entry, or nil if not found/expired
func (sc *SessionCache) entry(key cacheKey) *CachedSession {
	sc.mu.RLock()
	defer sc.mu.RUnlock()

	entry, ok := sc.entries[key]
	if !ok || time.Now().After(entry.ExpiresAt) {
		return nil
	}
	return entry
}

// NewSessionCache creates a new session cache and starts a background cleanup goroutine
func NewSessionCache() *SessionCache {
	sc := &SessionCache{
		entries: make(map[cacheKey]*CachedSession),
		stop:    make(chan struct{}),
	}
	go sc.cleanup()
	return sc
}

// Set stores a browser session (under its user and company) with a TTL; check is from before
// its permissions were read
func (sc *SessionCache) Set(sess *session.Session, ttl time.Duration, check SessionCheck) {
	sc.set(cacheKey{userID: sess.GetUserID(), company: sess.GetCompany()}, sess, ttl, check)
}

func (sc *SessionCache) set(key cacheKey, sess *session.Session, ttl time.Duration, check SessionCheck) {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	sc.entries[key] = &CachedSession{Session: sess, ExpiresAt: time.Now().Add(ttl), Check: check}
}

// Remove removes a user's browser session in a company from the cache
func (sc *SessionCache) Remove(userID, company string) {
	sc.remove(cacheKey{userID: userID, company: company})
}

func (sc *SessionCache) remove(key cacheKey) {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	delete(sc.entries, key)
}

// RemoveByUser removes all entries for a given user ID
func (sc *SessionCache) RemoveByUser(userID string) {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	for key := range sc.entries {
		if key.userID == userID {
			delete(sc.entries, key)
		}
	}
}

// RemoveByCompany removes all entries for a given company (renamed or deleted)
func (sc *SessionCache) RemoveByCompany(company string) {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	for key := range sc.entries {
		if key.company == company {
			delete(sc.entries, key)
		}
	}
}

// Stop stops the background cleanup goroutine
func (sc *SessionCache) Stop() {
	close(sc.stop)
}

// cleanup periodically removes expired entries
func (sc *SessionCache) cleanup() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			sc.mu.Lock()
			now := time.Now()
			for key, entry := range sc.entries {
				if now.After(entry.ExpiresAt) {
					delete(sc.entries, key)
				}
			}
			sc.mu.Unlock()
		case <-sc.stop:
			return
		}
	}
}
