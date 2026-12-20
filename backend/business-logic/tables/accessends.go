package tables

import (
	"time"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"github.com/hansjlachmann/goeasyerp/internal/trusted"
)

// A user's roles, API tokens and AI agent name the user and the company by their keys only. When
// one of the two is deleted they end with it, in the same transaction: otherwise a user or
// company made later under the same name would come with them.

// endAccess ends the access that names value in field ("user_id" or "company"): the role
// memberships are deleted, the API tokens revoked (they stay as history) and the AI agents
// deactivated. The delete itself was checked (CheckWrite of the user or company).
func endAccess(src ftables.Source, field string, value any) error {
	return trusted.Run(func() error {
		err := deleteMemberships(src, field, value)
		if err != nil {
			return err
		}
		err = revokeTokens(src, field, value)
		if err != nil {
			return err
		}
		return deactivateAgents(src, field, value)
	})
}

// deleteMemberships deletes the memberships one by one, so each is in the change log
func deleteMemberships(src ftables.Source, field string, value any) error {
	var members []*gtables.UserMember
	userMember := gtables.NewUserMember(src)
	userMember.SetRange(field, value)
	for found := userMember.FindSet(); found; found = userMember.Next() {
		member := gtables.NewUserMember(src)
		member.User_id = userMember.User_id
		member.Role_id = userMember.Role_id
		member.Company = userMember.Company
		members = append(members, member)
	}
	for _, member := range members {
		err := member.DeleteOrError(true)
		if err != nil {
			return err
		}
	}
	return nil
}

// revokeTokens revokes the API tokens not revoked yet
func revokeTokens(src ftables.Source, field string, value any) error {
	var ids []types.Code
	apiToken := gtables.NewAPIToken(src)
	apiToken.SetRange(field, value)
	for found := apiToken.FindSet(); found; found = apiToken.Next() {
		if !apiToken.Revoked {
			ids = append(ids, apiToken.Token_id)
		}
	}
	for _, id := range ids {
		token := gtables.NewAPIToken(src)
		err := token.GetOrError(id)
		if err != nil {
			return err
		}
		token.Revoked = true
		token.Revoked_at = types.NewDateTimeFromTime(time.Now().Truncate(time.Second))
		token.Revoked_by = types.NewCode(fcodeunits.CurrentUserID())
		err = token.ModifyOrError(false)
		if err != nil {
			return err
		}
	}
	return nil
}

// deactivateAgents switches the active AI agents off
func deactivateAgents(src ftables.Source, field string, value any) error {
	var ids []types.Code
	aiAgent := gtables.NewAIAgent(src)
	aiAgent.SetRange(field, value)
	for found := aiAgent.FindSet(); found; found = aiAgent.Next() {
		if aiAgent.Active {
			ids = append(ids, aiAgent.User_id)
		}
	}
	for _, id := range ids {
		agent := gtables.NewAIAgent(src)
		err := agent.GetOrError(id)
		if err != nil {
			return err
		}
		agent.Active = false
		err = agent.ModifyOrError(false)
		if err != nil {
			return err
		}
	}
	return nil
}
