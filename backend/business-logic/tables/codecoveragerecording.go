package tables

import (
	"time"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/codecoverage"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/objects"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/system"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// codeCoverageRecordingLogic is the business logic of table 2000000168 Code_Coverage_Recording:
// the last Code Coverage recording (one record), written by Start and Stop (the table API does
// not write it: posted).
type codeCoverageRecordingLogic struct{}

func init() { gtables.RegisterCodeCoverageRecordingLogic(codeCoverageRecordingLogic{}) }

// OnInsert runs before a new record is inserted
func (codeCoverageRecordingLogic) OnInsert(rec *gtables.CodeCoverageRecording) error {
	return nil
}

// OnModify runs before a record is modified
func (codeCoverageRecordingLogic) OnModify(rec *gtables.CodeCoverageRecording) error {
	return nil
}

// OnDelete runs before a record is deleted
func (codeCoverageRecordingLogic) OnDelete(rec *gtables.CodeCoverageRecording) error {
	return nil
}

// OnRename runs before a primary key field is changed (rec.OldValue has the old value)
func (codeCoverageRecordingLogic) OnRename(rec *gtables.CodeCoverageRecording) error {
	return nil
}

// objectTypeOption is an object type as the Object table numbers it (1 Table, 2 Page,
// 3 Report, 5 Codeunit; 0 blank: no object)
func objectTypeOption(objectType string) int {
	switch objectType {
	case objects.TypeTable:
		return 1
	case objects.TypePage:
		return 2
	case objects.TypeReport:
		return 3
	case objects.TypeCodeunit:
		return 5
	}
	return 0
}

// codeCoverageTableID is a table's number by the name it was registered with (its YAML name,
// or the registry name page functions use)
func codeCoverageTableID(name string) int {
	id, ok := gtables.TableIDByName(name)
	if ok {
		return id
	}
	factory, ok := gtables.GetTableFactory(name)
	if ok {
		return factory().GetTableID()
	}
	return 0
}

// StartCodeCoverage deletes the previous recording's objects and lines and notes the new
// recording (Start: one recording at a time, none kept)
func StartCodeCoverage(db database.Executor, dbType database.DBType, user string, startedAt time.Time) error {
	tx, err := ftables.BeginTransaction(db)
	if err != nil {
		return err
	}
	src := ftables.DBSource(tx, "", dbType)
	codeCoverageLine := gtables.NewCodeCoverageLine(src)
	codeCoverageLine.DeleteAll()
	codeCoverageObject := gtables.NewCodeCoverageObject(src)
	codeCoverageObject.DeleteAll()
	err = saveCodeCoverageRecording(src, func(rec *gtables.CodeCoverageRecording) {
		rec.Recorded_by = types.Code(user)
		rec.Started_at = types.NewDateTimeFromTime(startedAt)
		rec.Stopped_at = types.DateTime{}
		rec.Refused_requests = 0
		rec.No_of_objects = 0
		rec.No_of_lines = 0
	})
	if err != nil {
		_ = ftables.Rollback(tx)
		return err
	}
	return ftables.Commit(tx)
}

// saveCodeCoverageRecording changes the single recording record, inserting it when missing
func saveCodeCoverageRecording(src ftables.Source, change func(rec *gtables.CodeCoverageRecording)) error {
	rec := gtables.NewCodeCoverageRecording(src)
	found := rec.Get("")
	change(rec)
	if found {
		return rec.ModifyOrError(false)
	}
	return rec.InsertOrError(false)
}

// WriteCodeCoverage stores a finished recording: the objects that ran with their lines. Object
// names come from the Object table; otherName is the name of business logic without an object.
func WriteCodeCoverage(db database.Executor, dbType database.DBType, result *codecoverage.Result, otherName string) error {
	tx, err := ftables.BeginTransaction(db)
	if err != nil {
		return err
	}
	src := ftables.DBSource(tx, "", dbType)
	object := gtables.NewObject(src)
	var lines []*gtables.CodeCoverageLine
	var objectRecs []*gtables.CodeCoverageObject
	seen := map[[2]int]*gtables.CodeCoverageObject{}
	for _, o := range result.Objects {
		id := o.ID
		if o.Type == objects.TypeTable && id == 0 {
			id = codeCoverageTableID(o.Table)
		}
		typ := objectTypeOption(o.Type)
		if typ == 0 {
			id = 0
		}
		key := [2]int{typ, id}
		rec := seen[key]
		if rec == nil {
			rec = gtables.NewCodeCoverageObject(src)
			rec.Object_type = gtables.CodeCoverageObjectObject_type(typ)
			rec.Object_id = id
			rec.Object_name = types.Text(otherName)
			if typ != 0 {
				found := object.Get(map[string]interface{}{"type": typ, "id": id})
				if found {
					rec.Object_name = object.Name
				} else {
					rec.Object_name = types.Text(o.Table)
				}
			}
			seen[key] = rec
			objectRecs = append(objectRecs, rec)
		}
		if int(o.Hits) > rec.Hits {
			rec.Hits = int(o.Hits)
		}
		for _, l := range o.Lines {
			line := gtables.NewCodeCoverageLine(src)
			line.Object_type = gtables.CodeCoverageLineObject_type(typ)
			line.Object_id = id
			line.File = types.Text(system.CopyStr(l.Path, 1, 250))
			line.Line_no = int(l.Line)
			line.Code = types.Text(system.CopyStr(l.Code, 1, 250))
			line.Hits = int(l.Hits)
			line.Hit = l.Hits > 0
			line.Module = types.Text(system.CopyStr(l.Module, 1, 250))
			lines = append(lines, line)
			rec.No_of_lines++
			if line.Hit {
				rec.Lines_hit++
			}
		}
	}
	for _, rec := range objectRecs {
		if rec.No_of_lines > 0 {
			pct := types.NewDecimalFromInt(int64(rec.Lines_hit) * 100).Div(types.NewDecimalFromInt(int64(rec.No_of_lines)))
			rec.Coverage_pct = system.Round(pct, types.MustDecimal("0.1"))
		}
	}
	if len(objectRecs) > 0 {
		err = gtables.NewCodeCoverageObject(src).InsertAll(objectRecs, false)
		if err != nil {
			_ = ftables.Rollback(tx)
			return err
		}
	}
	if len(lines) > 0 {
		err = gtables.NewCodeCoverageLine(src).InsertAll(lines, false)
		if err != nil {
			_ = ftables.Rollback(tx)
			return err
		}
	}
	err = saveCodeCoverageRecording(src, func(rec *gtables.CodeCoverageRecording) {
		rec.Recorded_by = types.Code(result.User)
		rec.Started_at = types.NewDateTimeFromTime(result.StartedAt)
		rec.Stopped_at = types.NewDateTimeFromTime(result.StoppedAt)
		rec.Refused_requests = result.Refused
		rec.No_of_objects = len(objectRecs)
		rec.No_of_lines = len(lines)
	})
	if err != nil {
		_ = ftables.Rollback(tx)
		return err
	}
	return ftables.Commit(tx)
}
