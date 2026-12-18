package tables

import (
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// aPITokenLogic is the business logic of table 2000000160 API_Token. The table is posted (the
// table API never writes it); routine 910 creates and revokes the tokens. CheckWrite is a
// second guard: only a SUPER user writes a token.
type aPITokenLogic struct{}

func init() { gtables.RegisterAPITokenLogic(aPITokenLogic{}) }

// CheckWrite: a SUPER user of the token's company (or of all companies) creates and revokes
// tokens (routine 910): a token works as its user in its company
func (aPITokenLogic) CheckWrite(rec *gtables.APIToken, change ftables.ChangeType) error {
	err := apiTokenSuperIn(rec, rec.Company.String())
	if err != nil {
		return err
	}
	if change != ftables.ChangeInsertion && rec.XRec().Company != rec.Company {
		return apiTokenSuperIn(rec, rec.XRec().Company.String())
	}
	return nil
}

// apiTokenSuperIn refuses a user who is not SUPER in the token's company (or in all companies)
func apiTokenSuperIn(src ftables.Source, company string) error {
	if !SuperIn(src, company) {
		return apperrors.APITokenSuperOnly()
	}
	return nil
}
