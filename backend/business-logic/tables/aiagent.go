package tables

import (
	"errors"
	"net"
	"strings"

	fcodeunits "github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	apperrors "github.com/hansjlachmann/goeasyerp/backend/foundation/errors"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/mail"
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
	"github.com/hansjlachmann/goeasyerp/internal/trusted"
)

// aIAgentLogic is the business logic of table 2000000163 AI_Agent: a user of kind AI Agent the
// agent engine runs. Only SUPER users set agents up (they reach outside the installation:
// the AI service, the mailbox).
type aIAgentLogic struct{}

func init() { gtables.RegisterAIAgentLogic(aIAgentLogic{}) }

// CheckWrite: SUPER only
func (aIAgentLogic) CheckWrite(rec *gtables.AIAgent, change ftables.ChangeType) error {
	return aiSuperOnly(rec)
}

// aiModelPrices: what a model costs, in USD per million tokens — input, output, cache read,
// cache write (5 minutes). A model the list knows fills the agent's prices; another model
// keeps the prices typed.
var aiModelPrices = map[string][4]string{
	"claude-fable-5-2":  {"8", "40", "0.2", "10"},
	"claude-opus-5-5":   {"4", "20", "0.2", "5"},
	"claude-sonnet-5-5": {"2", "10", "0.1", "2.5"},
	"claude-haiku-5-5":  {"0.1", "0.5", "0.01", "0.125"},
}

// OnInsert: an active agent has what it needs to run
func (aIAgentLogic) OnInsert(rec *gtables.AIAgent) error {
	return checkAIAgentActive(rec)
}

// OnModify: a stored app password belongs to the mailbox it was entered for — when the IMAP
// server, port or mailbox address changes and the same change brings no new password, the
// password is cleared and must be entered again, so it is never sent to another host; then as
// OnInsert (an active agent needs its password, so the mailbox moves while the agent is off)
func (aIAgentLogic) OnModify(rec *gtables.AIAgent) error {
	xRec := rec.XRec()
	mailboxChanged := rec.Imap_server != xRec.Imap_server || rec.Imap_port != xRec.Imap_port ||
		rec.Mailbox_address != xRec.Mailbox_address
	if mailboxChanged && rec.App_password == xRec.App_password && rec.App_password != "" {
		rec.App_password = ""
		fcodeunits.Notify(i18n.GetInstance().Message("AI_AGENT_PASSWORD_CLEARED", fcodeunits.CurrentLanguage()))
	}
	return checkAIAgentActive(rec)
}

// OnDelete: the agent's skills go with it (its runs stay)
func (aIAgentLogic) OnDelete(rec *gtables.AIAgent) error {
	agentSkill := gtables.NewAIAgentSkill(rec)
	agentSkill.SetRange("agent_user_id", rec.User_id)
	_ = trusted.Run(func() error {
		agentSkill.DeleteAll()
		return nil
	})
	return nil
}

// OnValidate_User_id: the user's name as the description when there is none
func (aIAgentLogic) OnValidate_User_id(rec *gtables.AIAgent) error {
	if rec.Description == "" {
		user := gtables.NewUser(rec)
		if user.Get(rec.User_id) {
			rec.Description = types.Text(user.User_name.String())
		}
	}
	return nil
}

// OnValidate_Company: the agent's user has a role in the company (or in all companies)
func (aIAgentLogic) OnValidate_Company(rec *gtables.AIAgent) error {
	if rec.Company == "" {
		return nil
	}
	if !userHasRoleIn(rec, rec.User_id.String(), rec.Company.String()) {
		return apperrors.AIAgentNoRole(rec.User_id.String(), rec.Company.String())
	}
	return nil
}

// OnValidate_Provider_code: a new provider gives a blank Model its Default Model
func (aIAgentLogic) OnValidate_Provider_code(rec *gtables.AIAgent) error {
	if rec.Provider_code == "" || rec.Model != "" {
		return nil
	}
	provider := gtables.NewAIProvider(rec)
	if provider.Get(rec.Provider_code) {
		rec.Model = provider.Default_model
		setAIAgentPrices(rec)
	}
	return nil
}

// OnValidate_Model: a model the agent knows fills the prices
func (aIAgentLogic) OnValidate_Model(rec *gtables.AIAgent) error {
	rec.Model = types.Text(strings.TrimSpace(rec.Model.String()))
	setAIAgentPrices(rec)
	return nil
}

// setAIAgentPrices fills the prices of a model in aiModelPrices
func setAIAgentPrices(rec *gtables.AIAgent) {
	prices, ok := aiModelPrices[strings.ToLower(rec.Model.String())]
	if !ok {
		return
	}
	rec.Input_price = types.MustDecimal(prices[0])
	rec.Output_price = types.MustDecimal(prices[1])
	rec.Cache_read_price = types.MustDecimal(prices[2])
	rec.Cache_write_price = types.MustDecimal(prices[3])
}

// OnValidate_Active: an agent made active has what it needs to run
func (aIAgentLogic) OnValidate_Active(rec *gtables.AIAgent) error {
	return checkAIAgentActive(rec)
}

// checkAIAgentActive: an active agent has a provider, a model, a company where its user has a
// role, its mailbox and at least one skill; its user is not SUPER
func checkAIAgentActive(rec *gtables.AIAgent) error {
	if !rec.Active {
		return nil
	}
	userID := rec.User_id.String()
	plainPassword, err := rec.PlainApp_password()
	if err != nil {
		return err
	}
	needed := []struct{ field, value string }{
		{"provider_code", rec.Provider_code.String()},
		{"model", rec.Model.String()},
		{"company", rec.Company.String()},
		{"imap_server", rec.Imap_server.String()},
		{"mailbox_address", rec.Mailbox_address.String()},
		{"app_password", plainPassword},
		{"inbox_folder", rec.Inbox_folder.String()},
	}
	for _, need := range needed {
		if strings.TrimSpace(need.value) == "" {
			return apperrors.AIAgentActiveNeeds(gtables.AIAgentTableName, need.field, userID)
		}
	}
	if userIsSuperAnywhere(rec, userID) {
		return apperrors.AIAgentSuper(userID)
	}
	if !userHasRoleIn(rec, userID, rec.Company.String()) {
		return apperrors.AIAgentNoRole(userID, rec.Company.String())
	}
	agentSkill := gtables.NewAIAgentSkill(rec)
	agentSkill.SetRange("agent_user_id", rec.User_id)
	if !agentSkill.FindFirst() {
		return apperrors.AIAgentNoSkill(userID)
	}
	return nil
}

// OnValidate_Imap_server: a host name, or an IP address the server may connect to (as the SMTP
// server; a name is checked again on every connection)
func (aIAgentLogic) OnValidate_Imap_server(rec *gtables.AIAgent) error {
	server := strings.TrimSpace(rec.Imap_server.String())
	rec.Imap_server = types.Text(server)
	if server == "" {
		return nil
	}
	ip := net.ParseIP(strings.Trim(server, "[]"))
	if ip == nil {
		return nil
	}
	err := mail.CheckHost(server)
	var refused *mail.AddressRefusedError
	if errors.As(err, &refused) {
		return apperrors.AIAgentServerNotAllowed(server, refused.Reason)
	}
	return nil
}

// OnValidate_Allowed_senders: e-mail addresses or @domain, separated by ";", stored tidied
func (aIAgentLogic) OnValidate_Allowed_senders(rec *gtables.AIAgent) error {
	senders, err := ParseAllowedSenders(rec.Allowed_senders.String())
	if err != nil {
		return err
	}
	rec.Allowed_senders = types.Text(strings.Join(senders, "; "))
	return nil
}

// ParseAllowedSenders splits an Allowed Senders text into its entries in lower case: an e-mail
// address or @domain each; anything else is refused with the entry
func ParseAllowedSenders(text string) ([]string, error) {
	var senders []string
	for _, item := range mail.SplitAddressList(text) {
		entry := strings.ToLower(strings.TrimSpace(item))
		if strings.HasPrefix(entry, "@") {
			domain := entry[1:]
			if !validDomain(domain) {
				return nil, apperrors.AIAgentSender(item)
			}
		} else {
			_, err := mail.ParseAddressList(entry)
			if err != nil || strings.Count(entry, "@") != 1 {
				return nil, apperrors.AIAgentSender(item)
			}
		}
		senders = append(senders, entry)
	}
	return senders, nil
}

// validDomain: labels of letters, digits and hyphens, at least two of them
func validDomain(domain string) bool {
	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, r := range label {
			letter := r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-'
			if !letter {
				return false
			}
		}
	}
	return true
}

// userHasRoleIn: the user has a role in the company, or in all companies (blank)
func userHasRoleIn(src *gtables.AIAgent, userID, company string) bool {
	member := gtables.NewUserMember(src)
	member.SetRange("user_id", types.NewCode(strings.ToUpper(userID)))
	member.SetRange("company", "")
	if member.FindFirst() {
		return true
	}
	member.SetRange("company", company)
	return member.FindFirst()
}
