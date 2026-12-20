package tables

import (
	"database/sql"
	"sort"
	"strings"
	"sync"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
)

// Consistent: a table can be marked inconsistent within a transaction (record Consistent
// (false), e.g. G/L entries while a posting is not balanced yet); Commit refuses to commit the
// transaction while any table is inconsistent and rolls it back.
var (
	inconsistentMu sync.Mutex
	inconsistent   = map[database.Executor]map[string]bool{}
	txState        = map[database.Executor]map[string]any{}
	diagnoseMu     sync.Mutex
	diagnoses      = map[database.Executor]map[string]func() error{}
)

// OnInconsistent registers how to explain a table left inconsistent in the transaction exec:
// Commit calls diagnose before the rollback (the transaction's writes can still be read) and
// returns its error — e.g. the G/L entries that do not balance, by document and date, with the
// entries as the error's details. Without one Commit names the table. Outside a transaction
// it does nothing.
func OnInconsistent(exec database.Executor, table string, diagnose func() error) {
	_, ok := exec.(*sql.Tx)
	if !ok {
		return
	}
	diagnoseMu.Lock()
	defer diagnoseMu.Unlock()
	if diagnoses[exec] == nil {
		diagnoses[exec] = map[string]func() error{}
	}
	diagnoses[exec][table] = diagnose
}

// TransactionState is a value kept with the transaction exec under key (made by newValue the
// first time) and dropped when the transaction ends (Commit, Rollback) — e.g. the balance sums
// of the G/L entries posted in it, shared by all postings in the transaction. Outside a
// transaction (exec a database) there is nothing to keep it with: a new value every call.
func TransactionState(exec database.Executor, key string, newValue func() any) any {
	_, ok := exec.(*sql.Tx)
	if !ok {
		return newValue()
	}
	inconsistentMu.Lock()
	defer inconsistentMu.Unlock()
	if txState[exec] == nil {
		txState[exec] = map[string]any{}
	}
	value, ok := txState[exec][key]
	if !ok {
		value = newValue()
		txState[exec][key] = value
	}
	return value
}

// InTransaction reports whether exec is a database transaction (not the database itself)
func InTransaction(exec database.Executor) bool {
	_, ok := exec.(*sql.Tx)
	return ok
}

// RequireTransaction refuses work on table outside a transaction: a posting writes its entries
// in one, so that Commit can refuse it as a whole (the balance check) — on the database itself
// every entry would be saved at once
func RequireTransaction(exec database.Executor, table string) error {
	if InTransaction(exec) {
		return nil
	}
	return apperrors.NotInTransaction(table)
}

// SetConsistent marks a table consistent or inconsistent in the transaction exec. Marking it
// inconsistent outside a transaction is an error: no Commit would read the mark, and what was
// written is saved already.
func SetConsistent(exec database.Executor, table string, ok bool) error {
	if !ok && !InTransaction(exec) {
		return apperrors.NotInTransaction(table)
	}
	inconsistentMu.Lock()
	defer inconsistentMu.Unlock()
	if ok {
		delete(inconsistent[exec], table)
		if len(inconsistent[exec]) == 0 {
			delete(inconsistent, exec)
		}
		return nil
	}
	if inconsistent[exec] == nil {
		inconsistent[exec] = map[string]bool{}
	}
	inconsistent[exec][table] = true
	return nil
}

// Commit commits a transaction unless a table was left inconsistent in it (Consistent(false)):
// then it rolls the transaction back, reports the refusal (OnRefusedCommit) and returns an
// error naming the tables. While the commit guard refuses (a request's question not answered
// yet) it rolls back and returns the guard's error, without reporting a refusal.
func Commit(tx *sql.Tx) error {
	guard := commitGuard
	if guard != nil {
		err := guard()
		if err != nil {
			_ = Rollback(tx)
			return err
		}
	}
	tables, explain := clearConsistency(tx)
	if len(tables) > 0 {
		err := inconsistencyError(tables, explain)
		_ = Rollback(tx)
		refused(err)
		return err
	}
	run := takeAfterCommit(tx)
	err := tx.Commit()
	if err == nil {
		for _, fn := range run {
			fn()
		}
	}
	return err
}

var (
	afterCommitMu sync.Mutex
	afterCommit   = map[database.Executor]map[string]func(){}
)

// AfterCommit runs fn once the transaction exec is committed — when others can read what it
// wrote —, once per key however often it is registered, and never after a rollback. Outside a
// transaction the write is visible already: fn runs at once.
func AfterCommit(exec database.Executor, key string, fn func()) {
	if !InTransaction(exec) {
		fn()
		return
	}
	afterCommitMu.Lock()
	defer afterCommitMu.Unlock()
	if afterCommit[exec] == nil {
		afterCommit[exec] = map[string]func(){}
	}
	afterCommit[exec][key] = fn
}

// takeAfterCommit returns the functions registered for the transaction and forgets them
func takeAfterCommit(exec database.Executor) map[string]func() {
	afterCommitMu.Lock()
	defer afterCommitMu.Unlock()
	run := afterCommit[exec]
	delete(afterCommit, exec)
	return run
}

// commitGuard refuses every commit while it returns an error: an API request with a question the
// user has not answered yet (foundation/codeunits, questions.go) — its work is done again with
// the answer, so nothing of this round may be saved
var commitGuard func() error

// SetCommitGuard sets the commit guard (foundation/codeunits registers it)
func SetCommitGuard(guard func() error) {
	commitGuard = guard
}

var (
	refusedMu    sync.Mutex
	refusedHooks []func(err error)
)

// OnRefusedCommit registers what happens when Commit refuses a transaction (after its
// rollback): the server logs the refused posting for an administrator (table 904 Refused
// Posting, in a transaction of its own). The hook runs in the goroutine of the refused
// commit — the request's user and company are its context.
func OnRefusedCommit(hook func(err error)) {
	refusedMu.Lock()
	defer refusedMu.Unlock()
	refusedHooks = append(refusedHooks, hook)
}

// refused runs the OnRefusedCommit hooks
func refused(err error) {
	refusedMu.Lock()
	hooks := append([]func(error){}, refusedHooks...)
	refusedMu.Unlock()
	for _, hook := range hooks {
		hook(err)
	}
}

// Inconsistency is the error Commit would return for the transaction now (nil: it would
// commit), with the tables' explanations run — without committing or forgetting anything: a
// posting preview shows it and then rolls back
func Inconsistency(tx *sql.Tx) error {
	inconsistentMu.Lock()
	var tables []string
	for table := range inconsistent[tx] {
		tables = append(tables, table)
	}
	inconsistentMu.Unlock()
	if len(tables) == 0 {
		return nil
	}
	sort.Strings(tables)
	diagnoseMu.Lock()
	explain := map[string]func() error{}
	for table, diagnose := range diagnoses[tx] {
		explain[table] = diagnose
	}
	diagnoseMu.Unlock()
	return inconsistencyError(tables, explain)
}

// inconsistencyError is the error of a refused commit: the first registered explanation of an
// inconsistent table (OnInconsistent), else the tables named
func inconsistencyError(tables []string, explain map[string]func() error) error {
	for _, table := range tables {
		diagnose, ok := explain[table]
		if ok {
			err := diagnose()
			if err != nil {
				return err
			}
		}
	}
	return apperrors.Inconsistent(strings.Join(tables, ", "))
}

// Rollback rolls a transaction back and forgets its inconsistent tables
func Rollback(tx *sql.Tx) error {
	clearConsistency(tx)
	takeAfterCommit(tx)
	return tx.Rollback()
}

// clearConsistency returns the inconsistent tables of exec (sorted) and their explanations,
// and forgets them and the transaction's state
func clearConsistency(exec database.Executor) ([]string, map[string]func() error) {
	inconsistentMu.Lock()
	var tables []string
	for table := range inconsistent[exec] {
		tables = append(tables, table)
	}
	delete(inconsistent, exec)
	delete(txState, exec)
	inconsistentMu.Unlock()
	sort.Strings(tables)

	diagnoseMu.Lock()
	explain := diagnoses[exec]
	delete(diagnoses, exec)
	diagnoseMu.Unlock()
	return tables, explain
}
