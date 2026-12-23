package handlers

import (
	"errors"

	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
)

// refusedCodes are the errors of a write the user may not make (SUPER only, protected tables,
// another user's rows): answered 403 like a missing permission, so the refusal is a security
// event too (middleware.SecurityEvents)
var refusedCodes = map[apperrors.ErrorCode]bool{
	apperrors.ErrProtectedTable:        true,
	apperrors.ErrPermissionDenied:      true,
	apperrors.ErrCompanySuperOnly:      true,
	apperrors.ErrCompanyDeleteSuper:    true,
	apperrors.ErrOwnUserRowsOnly:       true,
	apperrors.ErrAppAuditSuperOnly:     true,
	apperrors.ErrAPITokenSuperOnly:     true,
	apperrors.ErrSMTPSetupSuperOnly:    true,
	apperrors.ErrAISuperOnly:           true,
	apperrors.ErrAIAgentRunSuper:       true,
	apperrors.ErrAIAgentStartSuper:     true,
	apperrors.ErrChangeLogSuperOnly:    true,
	apperrors.ErrRolesSuperOnly:        true,
	apperrors.ErrMemberSuperOnly:       true,
	apperrors.ErrMemberAllSuperOnly:    true,
	apperrors.ErrUserSuperOnly:         true,
	apperrors.ErrUserOwnSecurityFields: true,
}

// refusalStatus is the HTTP status of a write's error: 403 for a refusal, else 400
func refusalStatus(err error) int {
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) && refusedCodes[appErr.Code] {
		return 403
	}
	return 400
}
