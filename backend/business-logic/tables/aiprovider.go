package tables

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/functions"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/llm"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/mail"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/securitylog"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/system"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// aIProviderLogic is the business logic of table 2000000162 AI_Provider: the AI services the AI
// agents use. Only SUPER users change it (its API key reaches outside the installation), and a
// Base URL must be an https address the server may connect to (S49, as the SMTP server).
type aIProviderLogic struct{}

func init() {
	gtables.RegisterAIProviderLogic(aIProviderLogic{})
	functions.Register("table", gtables.AIProviderTableName, "TestConnection", functions.For(AIProviderTestConnection))
}

// CheckWrite: SUPER only
func (aIProviderLogic) CheckWrite(rec *gtables.AIProvider, change ftables.ChangeType) error {
	return aiSuperOnly(rec)
}

// OnModify: a stored API key belongs to the address it was entered for — when the Base URL
// changes and the same change brings no new key, the key is cleared and must be entered again,
// so it is never sent to another host
func (aIProviderLogic) OnModify(rec *gtables.AIProvider) error {
	xRec := rec.XRec()
	if rec.Base_url != xRec.Base_url && rec.Api_key == xRec.Api_key && rec.Api_key != "" {
		rec.Api_key = ""
		fcodeunits.Notify(i18n.GetInstance().Message("AI_PROVIDER_KEY_CLEARED", fcodeunits.CurrentLanguage()))
	}
	return nil
}

// NewAIProvider makes the provider's client (tests replace it with their fake service)
var NewAIProvider = func(rec *gtables.AIProvider) (llm.Provider, error) {
	key, err := rec.PlainApi_key()
	if err != nil {
		return nil, err
	}
	if key == "" {
		return nil, apperrors.AIProviderNoAPIKey(rec.Code.String())
	}
	return llm.NewAnthropic(llm.Config{APIKey: key, BaseURL: rec.Base_url.String()}), nil
}

// aiTestConnectionTimeout: how long Test Connection waits for the answer
const aiTestConnectionTimeout = 60 * time.Second

// OnValidate_Base_url: blank (the service's own address) or an https address without user,
// query or fragment whose host is not an address the server refuses to connect to; a name is
// checked again on every connection (foundation/llm)
func (aIProviderLogic) OnValidate_Base_url(rec *gtables.AIProvider) error {
	text := strings.TrimSpace(rec.Base_url.String())
	if text == "" {
		rec.Base_url = ""
		return nil
	}
	address, err := url.Parse(text)
	if err != nil || address.Scheme != "https" || address.Host == "" || address.User != nil || address.RawQuery != "" || address.Fragment != "" {
		return apperrors.AIProviderBaseURLHTTPS(text)
	}
	err = mail.CheckHost(address.Hostname())
	var refused *mail.AddressRefusedError
	if errors.As(err, &refused) {
		return apperrors.AIProviderBaseURLNotAllowed(text, refused.Reason)
	}
	rec.Base_url = types.Text(strings.TrimRight(text, "/"))
	return nil
}

// AIProviderTestConnection sends the provider a one-word request with its Default Model and
// keeps the outcome in Last Tested At / Last Test Result; a refusal is the error shown
func AIProviderTestConnection(rec *gtables.AIProvider) (fcodeunits.Result, error) {
	ts := i18n.GetInstance()
	lang := fcodeunits.CurrentLanguage()
	err := aiSuperOnly(rec)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	err = rec.TestField("default_model")
	if err != nil {
		return fcodeunits.Result{}, err
	}
	provider, err := NewAIProvider(rec)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), aiTestConnectionTimeout)
	defer cancel()
	resp, usage, turnErr := provider.Turn(ctx, llm.Request{
		Model:     rec.Default_model.String(),
		Effort:    "low",
		MaxTokens: 16,
		Messages:  []llm.Message{{Role: llm.RoleUser, Content: []llm.Block{llm.Text("Reply with the word OK.")}}},
	})
	var message string
	if turnErr == nil {
		message = system.StrSubstNo(ts.Message("AI_PROVIDER_TEST_OK", lang), resp.Model, fmt.Sprint(usage.InputTokens+usage.OutputTokens))
	} else {
		message = system.StrSubstNo(ts.Message("AI_PROVIDER_TEST_FAILED", lang), turnErr.Error())
		if errors.Is(turnErr, llm.ErrKeyRefused) {
			securitylog.Record(securitylog.Event{Kind: securitylog.AccessRefused, UserID: fcodeunits.CurrentUserID(),
				Company: fcodeunits.CurrentCompany(), Details: "AI provider " + rec.Code.String() + ": the API key was refused"})
		}
	}
	rec.Last_tested_at = types.NewDateTimeFromTime(time.Now().Truncate(time.Second))
	rec.Last_test_result = types.Text(system.CopyStr(message, 1, 250))
	err = rec.ModifyOrError(true)
	if err != nil {
		return fcodeunits.Result{}, err
	}
	if turnErr != nil {
		return fcodeunits.Result{}, apperrors.AIProviderTestFailed(rec.Code.String(), turnErr.Error())
	}
	return fcodeunits.Result{Success: true, Message: message, Refresh: true}, nil
}

// aiSuperOnly refuses a user who is not SUPER in all companies: the AI tables are global — the
// providers (their keys), the skills and the agents serve every company
func aiSuperOnly(src ftables.Source) error {
	if !SuperInAllCompanies(src) {
		return apperrors.AISuperOnly()
	}
	return nil
}
