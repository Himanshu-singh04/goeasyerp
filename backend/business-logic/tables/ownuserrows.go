package tables

import (
	"strings"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/internal/trusted"
)

// ownUserRowOnly: a user's own rows of a per-user table (User Preferences, User
// Personalization) are changed by that user only — or a SUPER user (to reset another user's
// layout)
func ownUserRowOnly(tableName, userID string) error {
	access := fcodeunits.CurrentAccess()
	if access == nil && trusted.WithoutUser() {
		return nil
	}
	if access != nil && (access.IsSuper || strings.EqualFold(access.GetUserID(), userID)) {
		return nil
	}
	return apperrors.OwnUserRowsOnly(tableName, userID)
}
