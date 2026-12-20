package tables

import (
	"fmt"
	"sort"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/company"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// companyLogic is the business logic of table 2000000006 Company
type companyLogic struct{}

func init() { gtables.RegisterCompanyLogic(companyLogic{}) }

// CheckWrite: a company is created by a SUPER user only, renamed and deleted by a SUPER user of
// that company (or of all companies) — a new one gets all
// the tables of a company, deleting one drops all its data (the API drops its tables after the
// delete). The name prefixes every table of the company ("name$Customer") and goes into SQL as
// part of their names: a new or changed one is a-z, 0-9, _ and - only (lower case, 2–50
// characters). The other fields take the permission to modify companies.
func (companyLogic) CheckWrite(rec *gtables.Company, change ftables.ChangeType) error {
	if change == ftables.ChangeDeletion {
		if !SuperIn(rec, rec.Name.String()) {
			return apperrors.CompanyDeleteSuperOnly(rec.Name.String())
		}
		return nil
	}
	if change == ftables.ChangeModification && rec.Name == rec.XRec().Name {
		if !fcodeunits.HasPermission(gtables.CompanyTableName, session.PermModify) {
			return apperrors.ProtectedTable(gtables.CompanyTableName)
		}
		return nil
	}
	err := companySuperOnly()
	if err != nil {
		return err
	}
	// a rename moves the company's data: a SUPER of that company (or of all) only
	if change == ftables.ChangeModification && !SuperIn(rec, rec.XRec().Name.String()) {
		return apperrors.CompanySuperOnly()
	}
	name, err := company.NormalizeName(rec.Name.String())
	if err != nil {
		return err
	}
	rec.Name = types.NewText(name)
	return nil
}

// companySuperOnly refuses a user who is not SUPER to create or rename a company
func companySuperOnly() error {
	if !fcodeunits.IsSuper() {
		return apperrors.CompanySuperOnly()
	}
	return nil
}

// OnDelete: the roles and API tokens given for the company end with it (the API then drops the
// company's tables in the same transaction)
func (companyLogic) OnDelete(rec *gtables.Company) error {
	return endAccess(rec, "company", rec.Name)
}

// OnRename (CheckWrite checked the user and the name): the name prefixes every table of the company ("name$Customer"), so the
// company's data moves with it: its tables, indexes and sequences are renamed and its
// indexes and SIFT totals built for the new name, in the transaction of the Modify (the
// API's modifyInTransaction). The generated Modify then carries the name over to User
// Member (table relation).
func (companyLogic) OnRename(rec *gtables.Company) error {
	oldName := rec.XRec().Name.String()
	newName, err := company.NormalizeName(rec.Name.String())
	if err != nil {
		return err
	}
	rec.Name = types.NewText(newName)
	if newName == oldName {
		return nil
	}

	var existing gtables.Company
	existing.InitWithDBType(rec.GetDB(), "", rec.GetDBType())
	if existing.Get(types.NewText(newName)) {
		return apperrors.CompanyAlreadyExists(newName)
	}

	err = company.RenameObjects(rec.GetDB(), rec.GetDBType(), oldName, newName)
	if err != nil {
		return err
	}
	return syncCompanyKeys(rec.GetDB(), rec.GetDBType(), newName)
}

// syncCompanyKeys creates the indexes and SIFT totals of every company table of company
// (after a rename: SQLite indexes and all SIFT objects are built again for the new name).
func syncCompanyKeys(db database.Executor, dbType database.DBType, companyName string) error {
	existing, err := company.Tables(db, dbType, companyName)
	if err != nil {
		return err
	}
	has := map[string]bool{}
	for _, name := range existing {
		has[name] = true
	}
	done := map[string]bool{}
	names := gtables.ListTableNames()
	sort.Strings(names)
	for _, name := range names {
		factory, ok := gtables.GetTableFactory(name)
		if !ok {
			continue
		}
		table := factory()
		table.InitWithDBType(db, companyName, dbType)
		syncer, ok := table.(interface {
			SyncKeys(db database.Executor, company string, dbType database.DBType) error
			IsGlobal() bool
		})
		if !ok || syncer.IsGlobal() || done[table.GetTableName()] || !has[companyName+"$"+table.GetTableName()] {
			continue
		}
		done[table.GetTableName()] = true
		err := syncer.SyncKeys(db, companyName, dbType)
		if err != nil {
			return fmt.Errorf("%s: %w", table.GetTableName(), err)
		}
	}
	return nil
}

// CreateCompanyTables creates every company table of the application in a company (global
// tables are left out) — for tests and tools that need a whole company
func CreateCompanyTables(db database.Executor, companyName string, dbType database.DBType) error {
	names := gtables.ListTableNames()
	sort.Strings(names)
	done := map[string]bool{}
	for _, name := range names {
		factory, ok := gtables.GetTableFactory(name)
		if !ok {
			continue
		}
		table := factory()
		creator, ok := table.(interface {
			CreateTableWithDBType(db database.Executor, company string, dbType database.DBType) error
			IsGlobal() bool
		})
		if !ok || creator.IsGlobal() || done[table.GetTableName()] {
			continue
		}
		done[table.GetTableName()] = true
		err := creator.CreateTableWithDBType(db, companyName, dbType)
		if err != nil {
			return fmt.Errorf("%s: %w", table.GetTableName(), err)
		}
	}
	return nil
}
