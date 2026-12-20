package middleware

import (
	"github.com/gofiber/fiber/v2"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/session"
)

// AIAgentSessionKey is the request's user value that carries an AI agent's session: the AI agent
// engine calls the API router in the server itself (no network, no cookie, no token) and puts the
// agent's session there. Only Go code can set a request's user values — nothing a client sends
// becomes one — so a request from the network can never act as an agent.
const AIAgentSessionKey = "goeasyerp.aiagent.session"

// aiAgentSession: the agent's session of a request the AI agent engine made, else nil
func aiAgentSession(c *fiber.Ctx) *session.Session {
	sess, ok := c.Context().UserValue(AIAgentSessionKey).(*session.Session)
	if !ok {
		return nil
	}
	return sess
}

// IsAIAgentRequest: the request was made by the AI agent engine for an agent
func IsAIAgentRequest(c *fiber.Ctx) bool {
	return aiAgentSession(c) != nil
}

// authenticateAIAgent: the auth middleware's path for the engine's requests — the agent's own
// session (its user's permissions in the agent's company); the user must still exist and be
// active, as for every session
func authenticateAIAgent(c *fiber.Ctx, sess *session.Session, cache *SessionCache) error {
	if !cache.active(sess.UserID) {
		c.Locals("session", (*session.Session)(nil))
		return c.Next()
	}
	c.Locals("session", sess)
	return c.Next()
}
