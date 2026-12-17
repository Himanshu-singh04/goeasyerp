package tables

import (
	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// aPITokenLogic is the business logic of table 2000000160 API_Token. The table is posted (the
// table API never writes it); routine 910 creates and revokes the tokens. CheckWrite is a
// second guard: only a SUPER user writes a token.
type aPITokenLogic struct{}

func init() { gtables.RegisterAPITokenLogic(aPITokenLogic{}) }

// CheckWrite: a SUPER user creates and revokes tokens (routine 910)
func (aPITokenLogic) CheckWrite(rec *gtables.APIToken, change ftables.ChangeType) error {
	return apiTokenSuperOnly()
}

// apiTokenSuperOnly refuses a user who is not SUPER
func apiTokenSuperOnly() error {
	if !fcodeunits.IsSuper() {
		return apperrors.APITokenSuperOnly()
	}
	return nil
}
