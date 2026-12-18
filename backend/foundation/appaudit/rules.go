package appaudit

import (
	"fmt"
	"slices"
)

// The app API: what an app's Go code may use. The lists grow with the app API — a package or
// function an app legitimately needs is added here (in the base's repository, reviewed), or
// approved for one app version as an exception.

// baseAllowed: the parts of GoEasyERP an app may import (path prefixes in the base module)
var baseAllowed = []string{
	"backend/generated/tables",       // the records: Get, Find, Insert, Modify, triggers …
	"backend/business-logic",         // business functions and events (salesposting.OnAfterPost …), but see baseDenied
	"backend/foundation/types",       // Code, Text, Decimal, Date …
	"backend/foundation/system",      // the classic functions (CalcDate, Round, StrSubstNo …)
	"backend/foundation/functions",   // page functions
	"backend/foundation/events",      // events
	"backend/foundation/codeunits",   // Result, dialogs (Message, Confirm, RequestInput), the run's user and language
	"backend/foundation/errors",      // translated errors
	"backend/foundation/i18n",        // translated texts
	"backend/foundation/format",      // dates and amounts for people
	"backend/foundation/dateformula", // date formulas
	"backend/foundation/flowfilter",  // FlowFilter expressions
}

// baseDenied: parts of GoEasyERP that would give an app the server's powers (checked before
// baseAllowed)
var baseDenied = []string{
	"backend/business-logic/apps",           // installing, enabling apps
	"backend/business-logic/migrations",     // schema changes
	"backend/business-logic/scheduler",      // runs jobs as other users
	"backend/business-logic/themerepo",      // downloads from GitHub
	"backend/business-logic/demodata",       // replaces a company's data
	"backend/business-logic/jobqueue",       // the mailer and SMTP settings
	"backend/business-logic/docmail",        // sends e-mail
	"backend/business-logic/refusedposting", // writes outside the transaction
	"backend/foundation/database",
	"backend/foundation/tables",
	"backend/foundation/secrets",
	"backend/foundation/session",
	"backend/foundation/mail",
	"backend/foundation/securitylog",
	"backend/foundation/themes",
	"backend/foundation/apps",
	"backend/foundation/appbundle",
	"backend/foundation/appaudit",
	"backend/foundation/extensions",
	"backend/foundation/company",
	"backend/foundation/sift",
	"backend/foundation/migrations",
	"backend/foundation/objects",
	"backend/foundation/pdf",
	"backend/api",
	"cmd",
	"tools",
}

// stdAllowed: standard library packages an app may import — computation only, no files,
// environment, processes or network
var stdAllowed = map[string]bool{
	"bufio": true, "bytes": true, "cmp": true, "context": true, "errors": true, "fmt": true,
	"io": true, "iter": true, "maps": true, "math": true, "math/big": true, "math/bits": true,
	"math/rand": true, "math/rand/v2": true, "regexp": true, "slices": true, "sort": true,
	"strconv": true, "strings": true, "sync": true, "sync/atomic": true, "time": true,
	"unicode": true, "unicode/utf8": true, "unicode/utf16": true, "html": true,
	"encoding/json": true, "encoding/csv": true, "encoding/base64": true, "encoding/hex": true,
	"encoding/xml": true, "encoding/binary": true,
	"hash": true, "hash/crc32": true, "hash/fnv": true,
	"crypto/sha256": true, "crypto/sha512": true, "crypto/sha1": true, "crypto/md5": true,
	"net/url": true, // parsing only
}

// stdDenied: refused standard library packages, with the reason
var stdDenied = map[string]string{
	"os":            "os reads the environment (the server's secrets) and files",
	"os/exec":       "os/exec runs programs on the server",
	"os/signal":     "os/signal reaches the server process",
	"os/user":       "os/user reads the server's users",
	"syscall":       "syscall calls the operating system directly",
	"plugin":        "plugin loads code at run time",
	"reflect":       "reflect gets around Go's type rules (private fields and methods)",
	"runtime":       "runtime reaches the server process's internals",
	"database/sql":  "database/sql reaches the database behind the base's checks",
	"io/ioutil":     "io/ioutil reads and writes files",
	"io/fs":         "io/fs reads files",
	"path/filepath": "path/filepath works on the server's files",
	"embed":         "embed: use //go:embed only through the base's API (not needed by apps)",
	"log":           "log writes to the server's log (use errors and messages)",
	"text/template": "templates can call functions given to them: not on the app allowlist yet",
	"html/template": "templates can call functions given to them: not on the app allowlist yet",
	"crypto/rand":   "not on the app allowlist yet",
	"crypto/tls":    "crypto/tls opens network connections",
}

// stdDeniedPrefixes: refused standard library trees
var stdDeniedPrefixes = map[string]string{
	"net/":      "the network: an app does not open connections",
	"net":       "the network: an app does not open connections",
	"runtime/":  "runtime reaches the server process's internals",
	"debug/":    "debug reads binaries and the process",
	"internal/": "internal packages of the standard library",
	"go/":       "the Go toolchain's packages",
	"os/":       "the operating system",
	"syscall/":  "syscall calls the operating system directly",
	"archive/":  "not on the app allowlist yet",
	"compress/": "not on the app allowlist yet",
	"crypto/":   "not on the app allowlist yet",
	"database/": "the database behind the base's checks",
	"testing":   "testing belongs in _test.go files",
	"expvar":    "expvar publishes the process's variables",
	"image":     "not on the app allowlist yet",
	"mime":      "not on the app allowlist yet",
	"log/":      "writes to the server's log",
}

// forbiddenNames: functions and methods an app may not call or use, whatever their package —
// the selector name is enough, as an app cannot reach a function without naming it (unsafe,
// reflect and linkname being refused)
var forbiddenNames = map[string]string{
	"GetDB":               "the record's database connection: SQL behind the base's checks, every company",
	"SetDB":               "puts a record on another database connection",
	"Exec":                "runs SQL on the database",
	"ExecContext":         "runs SQL on the database",
	"Query":               "runs SQL on the database",
	"QueryContext":        "runs SQL on the database",
	"QueryRow":            "runs SQL on the database",
	"QueryRowContext":     "runs SQL on the database",
	"Begin":               "opens a database transaction of its own",
	"BeginTx":             "opens a database transaction of its own",
	"Conn":                "a raw database connection",
	"ChangeCompany":       "reads and writes another company's data",
	"InitWithDBType":      "opens a table on a database the app chooses",
	"InitTemporary":       "opens a table on a database the app chooses",
	"SetCurrentAccess":    "takes another user's rights",
	"SetCurrentContext":   "takes another user's identity",
	"ClearCurrentContext": "drops the run's user",
	"KeepContext":         "gives a run another user's identity",
	"SetCurrentWorkDate":  "changes the run's work date behind the user",
	"SetCurrentDialog":    "takes over the run's dialog",
	"Consistent":          "marks a table consistent: gets around the G/L balance check",
	"DBSource":            "a record source on a database the app chooses",
	"CurrentAccess":       "the run's live session: its database connection and rights",
	"GetCurrentContext":   "the run's live context: its user, company and rights",
	"GetCurrentDialog":    "the run's dialog: answers the base's own questions",
	"TableFields":         "the shared field metadata the SQL is built from",
	"LoadDir":             "reads translation files from any folder",
	"Getenv":              "reads the server's environment (secrets)",
	"LookupEnv":           "reads the server's environment (secrets)",
	"Environ":             "reads the server's environment (secrets)",
}

// forbiddenFunctions: functions of one base package an app may not use, by import path (below the
// base module) and name
var forbiddenFunctions = map[string]map[string]string{
	"backend/business-logic/codeunits": {
		"Register": "the base's own registration, which hands over the database connection: use codeunits.RegisterRoutine",
	},
}

// closedRecords: the records of the security and system tables (protected: true in the table's
// definition; a test compares the two) — users, roles, permissions, tokens, apps and their builds,
// the Job Queue, mail and AI settings, change log, companies. An app has no business in them.
var closedRecords = []string{
	"AIAgent", "AIAgentSkill", "AIProvider", "AISkill", "APIToken", "AppAuditException", "AppBuild",
	"AppBuildSetup", "AppPackage", "BulkDeleteLog", "ChangeLogEntry", "ChangeLogSetup",
	"ChangeLogSetupField", "ChangeLogSetupTable", "Company", "DevelopmentCopy", "InstalledApp",
	"JobQueue", "Permission", "SMTPSetup", "SecurityEvent", "User", "UserMember", "UserRole",
}

// ClosedRecords lists the records an app's code may not use
func ClosedRecords() []string { return slices.Clone(closedRecords) }

func init() {
	const why = "a security or system table: closed to apps"
	const anyTable = "opens any table, the security and system tables too"
	names := map[string]string{
		"GetTableFactory": anyTable, "NewRecords": anyTable, "NewRecordByID": anyTable,
		"RegisterTableFactory": "replaces a table of the base",
	}
	for _, record := range closedRecords {
		names[record] = why
		names["New"+record] = why
		names["Get"+record] = why
		names["Register"+record+"Logic"] = why
	}
	forbiddenFunctions["backend/generated/tables"] = names
}

// forbiddenMethods: methods an app may not declare — what makes a type a source of records: a
// type of the app's own with them opens tables in a company (or database) the app chooses
var forbiddenMethods = map[string]string{
	"GetCompany": "a record source of the app's own: it would open records in a company the app chooses",
	"GetDB":      "a record source of the app's own: it would open records on a database the app chooses",
	"GetDBType":  "a record source of the app's own: it would open records on a database the app chooses",
}

// String is a finding as one line
func (f Finding) String() string {
	return fmt.Sprintf("[%s] %s:%d %s (%s)", f.Rule, f.File, f.Line, f.Detail, f.Key)
}
