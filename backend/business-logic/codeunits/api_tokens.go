package codeunits

import (
	"strings"
	"time"

	"github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/apitoken"
	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/database"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/functions"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/securitylog"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/system"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// APITokens - Routine 910: API Tokens. A SUPER user creates a token for a user in one company
// (page 918 API Tokens → Create API Token): an outside program sends it as "Authorization:
// Bearer gee_<token id>_<secret>" and works as that user in that company, with that user's
// permissions there (the auth middleware). The token is shown once, in the routine's message;
// only the SHA-256 of the secret is stored. Revoke API Token (table:API_Token.Revoke) ends a
// token; tokens are never changed otherwise. No token for a user with the role SUPER (a token
// is for an integration, not for administration).
const APITokensID = 910
const APITokensName = "api-tokens"

// apiTokenValidFor: the expiry the dialog starts with
const apiTokenValidFor = "<1Y>"

func init() {
	Register(APITokensID, APITokensName, NewAPITokens)
	functions.Register("table", gtables.APITokenTableName, "Revoke", functions.For(RevokeAPIToken), functions.WithDialog())
}

type APITokens struct {
	db      database.Executor
	company string
	dbType  database.DBType
}

// NewAPITokens creates a new instance of the routine
func NewAPITokens(db database.Executor, company string, dbType database.DBType) fcodeunits.Codeunit {
	return &APITokens{db: db, company: company, dbType: dbType}
}

func (c *APITokens) ID() int                    { return APITokensID }
func (c *APITokens) Name() string               { return APITokensName }
func (c *APITokens) SourceTable() string        { return gtables.APITokenTableName }
func (c *APITokens) UsesProgress() bool         { return true } // it asks for the token's user and company
func (c *APITokens) GetDB() database.Executor   { return c.db }
func (c *APITokens) GetCompany() string         { return c.company }
func (c *APITokens) GetDBType() database.DBType { return c.dbType }

// Run asks for the user, company, description and expiry, creates the token and shows it once
func (c *APITokens) Run(record interface{}) (fcodeunits.Result, error) {
	ts := i18n.GetInstance()
	lang := fcodeunits.CurrentLanguage()
	err := apiTokenSuperOnly()
	if err != nil {
		return fcodeunits.Result{}, err
	}
	expires, err := system.CalcDate(apiTokenValidFor, system.Today())
	if err != nil {
		return fcodeunits.Result{}, err
	}
	answer := fcodeunits.RequestInput(ts.Message("API_TOKEN_CREATE_TITLE", lang), []fcodeunits.InputField{
		{Name: "user_id", Label: ts.Message("API_TOKEN_USER", lang), Type: "text", Required: true, Lookup: c.userLookup(lang)},
		{Name: "company", Label: ts.Message("API_TOKEN_COMPANY", lang), Type: "text", Required: true, Default: c.company, Lookup: c.companyLookup(lang)},
		{Name: "description", Label: ts.Message("API_TOKEN_DESCRIPTION", lang), Type: "text"},
		{Name: "expires_at", Label: ts.Message("API_TOKEN_EXPIRES", lang), Type: "date", Required: true, Default: system.Format(expires)},
	})
	if answer == nil {
		return fcodeunits.Result{Success: true}, nil
	}
	token, err := c.CreateToken(answer["user_id"], answer["company"], answer["description"], answer["expires_at"])
	if err != nil {
		return fcodeunits.Result{}, err
	}
	result := system.Message(ts.Message("API_TOKEN_CREATED", lang), token)
	result.Refresh = true
	return result, nil
}

// CreateToken checks the user and company, stores the new token's hash and returns the token
// (the only time it exists outside the caller)
func (c *APITokens) CreateToken(userID, company, description, expiresAt string) (string, error) {
	err := apiTokenSuperOnly()
	if err != nil {
		return "", err
	}
	user := gtables.NewUser(c)
	err = user.GetOrError(types.NewCode(strings.ToUpper(strings.TrimSpace(userID))))
	if err != nil {
		return "", err
	}
	if !user.Active {
		return "", apperrors.APITokenUserInactive(user.User_id.String())
	}
	if user.Kind == gtables.User_Kind.AIAgent {
		return "", apperrors.APITokenAIAgent(user.User_id.String())
	}
	companyRec := gtables.NewCompany(c)
	err = companyRec.GetOrError(types.NewText(strings.TrimSpace(company)))
	if err != nil {
		return "", err
	}
	company = companyRec.Name.String()
	// the token works in that company: a SUPER of that company (or of all) only
	if !tables.SuperIn(c, company) {
		return "", apiTokenRefused(company)
	}
	if apiTokenUserIsSuper(c, user.User_id.String()) {
		return "", apperrors.APITokenSuperUser(user.User_id.String())
	}
	hasRoles, _, _ := session.LoadPermissions(c.db, c.dbType, user.User_id.String(), company)
	if !hasRoles {
		return "", apperrors.CompanyAccessDenied(company)
	}
	expires, err := types.NewDateFromString(strings.TrimSpace(expiresAt))
	if err != nil || !expires.After(system.Today()) {
		return "", apperrors.APITokenExpiry()
	}

	id, token, hash, err := apitoken.New()
	if err != nil {
		return "", err
	}
	rec := gtables.NewAPIToken(c)
	rec.Token_id = types.NewCode(id)
	rec.User_id = user.User_id
	rec.Company = types.NewText(company)
	rec.Description = types.NewText(strings.TrimSpace(description))
	rec.Token_hash = types.NewText(hash)
	rec.Created_at = types.NewDateTimeFromTime(time.Now().Truncate(time.Second))
	rec.Created_by = types.NewCode(fcodeunits.CurrentUserID())
	rec.Expires_at = expires
	err = rec.InsertOrError(true)
	if err != nil {
		return "", err
	}
	securitylog.Record(securitylog.Event{Kind: securitylog.TokenCreated, UserID: user.User_id.String(), Company: company,
		Details: "token " + id + " created by " + fcodeunits.CurrentUserID() + ", expires " + expires.String()})
	return token, nil
}

// RevokeAPIToken ends the token (after a question): Revoked, when and by whom
func RevokeAPIToken(rec *gtables.APIToken) (fcodeunits.Result, error) {
	ts := i18n.GetInstance()
	lang := fcodeunits.CurrentLanguage()
	err := apiTokenSuperOnly()
	if err != nil {
		return fcodeunits.Result{}, err
	}
	if rec.Revoked {
		return fcodeunits.Result{}, apperrors.APITokenRevoked(rec.Token_id.String())
	}
	if system.CanConfirm() && !system.Confirm(ts.Message("API_TOKEN_REVOKE_CONFIRM", lang), rec.Token_id.String(), rec.User_id.String()) {
		return fcodeunits.Result{Success: true}, nil
	}
	err = RevokeToken(rec)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	return fcodeunits.Result{Success: true, Refresh: true}, nil
}

// RevokeToken marks the token revoked; from now on the auth middleware refuses it
func RevokeToken(rec *gtables.APIToken) error {
	err := apiTokenSuperOnly()
	if err != nil {
		return err
	}
	if !tables.SuperIn(rec, rec.Company.String()) {
		return apiTokenRefused(rec.Company.String())
	}
	rec.Revoked = true
	rec.Revoked_at = types.NewDateTimeFromTime(time.Now().Truncate(time.Second))
	rec.Revoked_by = types.NewCode(fcodeunits.CurrentUserID())
	err = rec.ModifyOrError(true)
	if err != nil {
		return err
	}
	securitylog.Record(securitylog.Event{Kind: securitylog.TokenRevoked, UserID: rec.User_id.String(), Company: rec.Company.String(),
		Details: "token " + rec.Token_id.String() + " revoked by " + fcodeunits.CurrentUserID()})
	return nil
}

// apiTokenRefused: the user is SUPER, but not in the token's company (nor in all companies)
func apiTokenRefused(company string) error {
	securitylog.Record(securitylog.Event{Kind: securitylog.AccessRefused, UserID: fcodeunits.CurrentUserID(),
		Company: fcodeunits.CurrentCompany(), Details: "API token for company " + company + " (SUPER of that company only)"})
	return apperrors.APITokenSuperOnly()
}

// apiTokenSuperOnly refuses a user who is not SUPER
func apiTokenSuperOnly() error {
	if !fcodeunits.IsSuper() {
		securitylog.Record(securitylog.Event{Kind: securitylog.AccessRefused, UserID: fcodeunits.CurrentUserID(),
			Company: fcodeunits.CurrentCompany(), Details: "API token action (SUPER only)"})
		return apperrors.APITokenSuperOnly()
	}
	return nil
}

// apiTokenUserIsSuper: the user has the role SUPER in some company (or in all of them)
func apiTokenUserIsSuper(src ftables.Source, userID string) bool {
	member := gtables.NewUserMember(src)
	member.SetRange("user_id", types.NewCode(userID))
	member.SetRange("role_id", types.NewCode("SUPER"))
	return member.FindFirst()
}

// userLookup: the active users to pick from
func (c *APITokens) userLookup(lang string) *fcodeunits.InputLookup {
	user := gtables.NewUser(c)
	lookup := &fcodeunits.InputLookup{
		Columns:  []fcodeunits.InputLookupColumn{{Source: "user_id", Width: 150}, {Source: "user_name", Width: 250}},
		Rows:     []map[string]interface{}{},
		Captions: map[string]string{"user_id": user.GetFieldCaption("user_id", lang), "user_name": user.GetFieldCaption("user_name", lang)},
	}
	user.SetRange("active", true)
	for found := user.FindSet(); found; found = user.Next() {
		lookup.Rows = append(lookup.Rows, map[string]interface{}{"_key": user.User_id.String(), "user_id": user.User_id.String(), "user_name": user.User_name.String()})
	}
	return lookup
}

// companyLookup: the companies to pick from
func (c *APITokens) companyLookup(lang string) *fcodeunits.InputLookup {
	company := gtables.NewCompany(c)
	lookup := &fcodeunits.InputLookup{
		Columns:  []fcodeunits.InputLookupColumn{{Source: "name", Width: 200}, {Source: "display_name", Width: 250}},
		Rows:     []map[string]interface{}{},
		Captions: map[string]string{"name": company.GetFieldCaption("name", lang), "display_name": company.GetFieldCaption("display_name", lang)},
	}
	for found := company.FindSet(); found; found = company.Next() {
		lookup.Rows = append(lookup.Rows, map[string]interface{}{"_key": company.Name.String(), "name": company.Name.String(), "display_name": company.Display_name.String()})
	}
	return lookup
}
