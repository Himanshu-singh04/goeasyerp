package tables

import (
	ftables "github.com/hansjlachmann/goeasyerp/backend/foundation/tables"
	gtables "github.com/hansjlachmann/goeasyerp/backend/generated/tables"
)

// aIAgentSkillLogic is the business logic of table 2000000165 AI_Agent_Skill: the skills an AI
// agent has, in the order of Sequence. SUPER only.
type aIAgentSkillLogic struct{}

func init() { gtables.RegisterAIAgentSkillLogic(aIAgentSkillLogic{}) }

// CheckWrite: SUPER only
func (aIAgentSkillLogic) CheckWrite(rec *gtables.AIAgentSkill, change ftables.ChangeType) error {
	return aiSuperOnly(rec)
}

// aiSkillSequenceStep: a new skill comes after the agent's others, in steps of 10
const aiSkillSequenceStep = 10

// OnInsert: a new skill without a sequence comes last
func (aIAgentSkillLogic) OnInsert(rec *gtables.AIAgentSkill) error {
	if rec.Sequence == 0 {
		agentSkill := gtables.NewAIAgentSkill(rec)
		agentSkill.SetRange("agent_user_id", rec.Agent_user_id)
		last := 0
		for found := agentSkill.FindSet(); found; found = agentSkill.Next() {
			if agentSkill.Sequence > last {
				last = agentSkill.Sequence
			}
		}
		rec.Sequence = last + aiSkillSequenceStep
	}
	return nil
}
