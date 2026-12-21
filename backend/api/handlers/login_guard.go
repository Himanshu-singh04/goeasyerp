package handlers

import (
	"crypto/sha256"
	"database/sql"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/hansjlachmann/goeasyerp/backend/api/middleware"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/securitylog"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// Failed logins, so a password is not guessed — and so nobody can lock another user out (S20,
// S32). Three parts, kept in memory per server:
//   - per user ID and address: loginMaxFailures failures within loginFailureWindow lock that
//     address for that user ID for loginLockout (its correct password too) — whoever guesses
//     locks out only themselves;
//   - per user ID, from every address: after loginBrakeAfter failures each further attempt waits
//     a delay that doubles with every failure (1 s, 2 s, 4 s … loginBrakeMax); an attempt before
//     it is refused without a password check — guessing from many addresses becomes slow, and
//     nobody is shut out for long;
//   - an address the user ID logged in from before (within loginKnownAddressTTL) is not braked:
//     the user's own office keeps working while someone elsewhere guesses at the user ID.
//
// A successful login clears the address's failures and the user ID's brake. User IDs that do
// not exist count as well, so the answer does not tell which exist.
//
// The memory is bounded (S81): a key has a limited length, entries that are over are dropped
// every loginPruneEvery, and a full map makes room by dropping the entry that matters least —
// never by not counting. After a restart the known addresses are read from the security events
// (RememberLogins).
const (
	loginMaxFailures      = 10
	loginFailureWindow    = 15 * time.Minute
	loginLockout          = 15 * time.Minute
	loginBrakeAfter       = 10
	loginBrakeMax         = 60 * time.Second
	loginKnownAddressTTL  = 90 * 24 * time.Hour
	loginKnownPerUser     = 20    // known addresses kept per user ID
	loginGuardMaxEntries  = 10000 // entries per map at most (typed IDs and addresses count too)
	loginBrakeQuietPeriod = loginFailureWindow
	loginPruneEvery       = time.Minute
	loginKeyMaxBytes      = 200 // a User ID has 50 characters of at most 4 bytes
)

// loginFailures: the failures of a user ID from one address
type loginFailures struct {
	count       int
	exists      bool      // the user exists (or the entry is the server's own, e.g. the API tokens')
	first       time.Time // the first failure of the window
	lockedUntil time.Time
}

// loginBrake: the failures of a user ID from every address
type loginBrake struct {
	count     int
	exists    bool      // the user exists
	last      time.Time // the last failure
	notBefore time.Time // no attempt before
}

type loginGuard struct {
	mu        sync.Mutex
	failures  map[string]*loginFailures       // user ID + address
	brakes    map[string]*loginBrake          // user ID
	checking  map[string]bool                 // keys whose password is being checked (begin)
	addresses map[string]map[string]time.Time // user ID → address → last successful login
	pruned    time.Time                       // when prune ran last
	now       func() time.Time
}

func newLoginGuard() *loginGuard {
	return &loginGuard{
		failures:  map[string]*loginFailures{},
		brakes:    map[string]*loginBrake{},
		checking:  map[string]bool{},
		addresses: map[string]map[string]time.Time{},
		now:       time.Now,
	}
}

// logins is the server's login guard
var logins = newLoginGuard()

// loginKey is a typed user ID as the guard's maps hold it: a copy, as the ID may point into the
// request's buffer, which the next request reuses
func loginKey(userID string) string {
	return boundedKey(strings.ToUpper(strings.TrimSpace(userID)))
}

// boundedKey is a copy of a short text and a hash of a long one, so a typed text takes little
// memory whatever its length. A text with a zero byte is hashed too: it can be neither a hash
// nor one of the server's own keys (apiTokenKey …), which start with one.
func boundedKey(text string) string {
	if len(text) <= loginKeyMaxBytes && !strings.Contains(text, "\x00") {
		return strings.Clone(text)
	}
	hash := sha256.Sum256([]byte(text))
	return "\x00#" + string(hash[:])
}

// The keys of what the guard counts besides the logins of a typed user ID
const (
	apiTokenKey   = "\x00API TOKEN"
	setupTokenKey = "\x00SETUP TOKEN"
)

// passwordChangeKey: the wrong current passwords of a logged-in user count on their own, so
// nobody without a session can stop the user from changing the password
func passwordChangeKey(userID string) string {
	return "\x00PASSWORD " + loginKey(userID)
}

func failureKey(key, address string) string {
	return key + "\x00" + boundedKey(address)
}

// locked reports whether the user ID may not log in from the address now
func (g *loginGuard) locked(userID, address string) bool {
	return g.lockedKey(loginKey(userID), address)
}

func (g *loginGuard) lockedKey(key, address string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	if g.addressLocked(key, address, now) {
		return true
	}
	if g.knownAddress(key, address, now) {
		return false
	}
	b := g.brakes[key]
	if b == nil || b.notBefore.IsZero() {
		return false
	}
	if now.Before(b.notBefore) {
		return true
	}
	// the attempt is reserved as it is admitted: others arriving while its password is checked
	// wait for the next delay, not only for the failure counted afterwards (a success clears it)
	b.notBefore = now.Add(brakeDelay(b.count - loginBrakeAfter))
	return false
}

// begin starts the check of a key's password; false while another check of it runs (end
// finishes it)
func (g *loginGuard) begin(key string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.checking[key] {
		return false
	}
	g.checking[key] = true
	return true
}

// end finishes the check begin started
func (g *loginGuard) end(key string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.checking, key)
}

// addressLocked: the address has too many failures for the key (g.mu held)
func (g *loginGuard) addressLocked(key, address string, now time.Time) bool {
	f := g.failures[failureKey(key, address)]
	return f != nil && now.Before(f.lockedUntil)
}

// knownAddress: the user ID logged in from the address within loginKnownAddressTTL
func (g *loginGuard) knownAddress(key, address string, now time.Time) bool {
	last, ok := g.addresses[key][address]
	return ok && now.Sub(last) < loginKnownAddressTTL
}

// failed counts a failed login of an existing user from the address; true when this failure
// locks the address for the user ID
func (g *loginGuard) failed(userID, address string) bool {
	return g.failedKey(loginKey(userID), address, true)
}

// failedUnknown counts a failed login of a user ID that does not exist, as failed does; in a
// full guard it gives way to the existing users' entries
func (g *loginGuard) failedUnknown(userID, address string) bool {
	return g.failedKey(loginKey(userID), address, false)
}

func (g *loginGuard) failedKey(key, address string, exists bool) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	g.pruneNowAndThen(now)
	lockedNow := g.countAddress(key, address, exists, now)
	g.countUser(key, exists, now)
	return lockedNow
}

// countAddress counts a failure of the key from the address; true when it locks the address
// (g.mu held)
func (g *loginGuard) countAddress(key, address string, exists bool, now time.Time) bool {
	entry := failureKey(key, address)
	f := g.failures[entry]
	if f == nil || now.Sub(f.first) > loginFailureWindow && !now.Before(f.lockedUntil) {
		if f == nil {
			makeRoom(g.failures, func(f *loginFailures) rank { return rank{f.exists, f.count, f.first} })
		}
		f = &loginFailures{first: now, exists: exists}
		g.failures[entry] = f
	}
	f.count++
	if f.count < loginMaxFailures {
		return false
	}
	lockedNow := !now.Before(f.lockedUntil) // not locked already
	f.lockedUntil = now.Add(loginLockout)
	return lockedNow
}

// countUser counts a failure of the key from anywhere, which brakes the key after
// loginBrakeAfter of them (g.mu held)
func (g *loginGuard) countUser(key string, exists bool, now time.Time) {
	b := g.brakes[key]
	if b == nil || now.Sub(b.last) > loginBrakeQuietPeriod {
		if b == nil {
			makeRoom(g.brakes, func(b *loginBrake) rank { return rank{b.exists, b.count, b.last} })
		}
		b = &loginBrake{exists: exists}
		g.brakes[key] = b
	}
	b.count++
	b.last = now
	if b.count > loginBrakeAfter {
		b.notBefore = now.Add(brakeDelay(b.count - loginBrakeAfter))
	}
}

// rank orders the entries of a full map: the first to go are those of user IDs that do not
// exist, then those with the fewest failures, then the oldest — so typing many made-up user
// IDs does not push out the failures of a user someone guesses at
type rank struct {
	exists bool
	count  int
	at     time.Time
}

func (r rank) before(other rank) bool {
	if r.exists != other.exists {
		return !r.exists
	}
	if r.count != other.count {
		return r.count < other.count
	}
	return r.at.Before(other.at)
}

// makeRoom drops the entry with the lowest rank when the map is full
func makeRoom[E any](entries map[string]E, rankOf func(E) rank) {
	if len(entries) < loginGuardMaxEntries {
		return
	}
	lowestKey := ""
	var lowest rank
	found := false
	for key, entry := range entries {
		r := rankOf(entry)
		if !found || r.before(lowest) {
			lowestKey, lowest, found = key, r, true
		}
	}
	delete(entries, lowestKey)
}

// brakeDelay: the wait after the n-th failure beyond loginBrakeAfter (1 s, 2 s, 4 s …,
// loginBrakeMax at most)
func brakeDelay(n int) time.Duration {
	delay := time.Second
	for i := 1; i < n && delay < loginBrakeMax; i++ {
		delay *= 2
	}
	return min(delay, loginBrakeMax)
}

// succeeded clears the address's failures and the user ID's brake, and remembers the address
func (g *loginGuard) succeeded(userID, address string) {
	key := loginKey(userID)
	g.clear(key, address)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.remember(key, address, g.now())
}

// clear forgets the key's failures from the address and its brake
func (g *loginGuard) clear(key, address string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.failures, failureKey(key, address))
	delete(g.brakes, key)
}

// remember notes that the user ID logged in from the address (g.mu held)
func (g *loginGuard) remember(key, address string, at time.Time) {
	known := g.addresses[key]
	if known == nil {
		makeRoom(g.addresses, func(known map[string]time.Time) rank {
			var last time.Time
			for _, t := range known {
				if t.After(last) {
					last = t
				}
			}
			return rank{at: last}
		})
		known = map[string]time.Time{}
		g.addresses[key] = known
	}
	last, ok := known[address]
	if ok && !at.After(last) {
		return
	}
	if !ok && len(known) >= loginKnownPerUser {
		oldest := ""
		for a, t := range known {
			if oldest == "" || t.Before(known[oldest]) {
				oldest = a
			}
		}
		delete(known, oldest)
	}
	known[strings.Clone(address)] = at
}

// RememberLogins reads the addresses the users logged in from within loginKnownAddressTTL from
// the security events, so a restart does not brake users at their usual place
func RememberLogins(db *sql.DB, dbType database.DBType) {
	logins.readKnown(db, dbType)
}

func (g *loginGuard) readKnown(db *sql.DB, dbType database.DBType) {
	securityEvent := gtables.NewSecurityEvent(ftables.DBSource(db, "", dbType))
	from := g.now().Add(-loginKnownAddressTTL).UTC().Format("2006-01-02T15:04:05")
	securityEvent.SetRange("event", int(securitylog.Login))
	securityEvent.SetFilter("occurred_at", from+"..")
	g.mu.Lock()
	defer g.mu.Unlock()
	for found := securityEvent.FindSet(); found; found = securityEvent.Next() {
		if securityEvent.Address != "" {
			g.remember(loginKey(securityEvent.User_id.String()), middleware.AddressKey(securityEvent.Address.String()), securityEvent.Occurred_at.Time)
		}
	}
}

// pruneNowAndThen prunes when the last time is loginPruneEvery ago (g.mu held)
func (g *loginGuard) pruneNowAndThen(now time.Time) {
	if now.Sub(g.pruned) >= loginPruneEvery {
		g.prune(now)
		g.pruned = now
	}
}

// prune drops the entries whose window, lockout or brake is over and the addresses not used
// for loginKnownAddressTTL
func (g *loginGuard) prune(now time.Time) {
	for key, f := range g.failures {
		if now.Sub(f.first) > loginFailureWindow && !now.Before(f.lockedUntil) {
			delete(g.failures, key)
		}
	}
	for key, b := range g.brakes {
		if now.Sub(b.last) > loginBrakeQuietPeriod && !now.Before(b.notBefore) {
			delete(g.brakes, key)
		}
	}
	for user, known := range g.addresses {
		for address, last := range known {
			if now.Sub(last) >= loginKnownAddressTTL {
				delete(known, address)
			}
		}
		if len(known) == 0 {
			delete(g.addresses, user)
		}
	}
}

// dummyHash is a bcrypt hash of a random password, checked for user IDs that do not exist
var dummyHash = sync.OnceValue(func() []byte {
	hash, err := bcrypt.GenerateFromPassword([]byte(time.Now().String()), bcrypt.DefaultCost)
	if err != nil {
		return nil
	}
	return hash
})

// checkDummyPassword takes as long as checking a real password (the result is always no)
func checkDummyPassword(password string) {
	_ = bcrypt.CompareHashAndPassword(dummyHash(), []byte(password))
}

// addressGuard counts the failures of a secret that belongs to no user ID (API tokens, the
// setup token) per address in the login guard: an address with loginMaxFailures failures within
// loginFailureWindow is locked for loginLockout. Only the address's own lock applies — the brake
// over every address would let a guesser stop the integrations, or the installer, elsewhere.
type addressGuard struct {
	guard *loginGuard
	key   string
}

// APITokenGuard counts failed API token attempts (addressGuard)
type APITokenGuard = addressGuard

// NewAPITokenGuard: the server's guard for API tokens
func NewAPITokenGuard() APITokenGuard { return addressGuard{guard: logins, key: apiTokenKey} }

// setupTokenGuard: the server's guard for the setup token of the first user
func setupTokenGuard() addressGuard { return addressGuard{guard: logins, key: setupTokenKey} }

// Locked: the address is locked
func (a addressGuard) Locked(address string) bool {
	g := a.guard
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.addressLocked(a.key, address, g.now())
}

// Failed counts a refused attempt from the address
func (a addressGuard) Failed(address string) { a.failed(address) }

// failed: as Failed; true when this failure locks the address
func (a addressGuard) failed(address string) bool {
	g := a.guard
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	g.pruneNowAndThen(now)
	return g.countAddress(a.key, address, true, now)
}

// Succeeded clears the address's failures (a valid token)
func (a addressGuard) Succeeded(address string) { a.guard.clear(a.key, address) }
