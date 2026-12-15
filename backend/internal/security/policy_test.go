package security

import "testing"

func TestDecide(t *testing.T) {
    cases := []struct {
        name   string
        actor  Actor
        action Action
        want   bool
    }{
        {"user can ingest", ActorUser, ActionIngestDocument, true},
        {"user can read", ActorUser, ActionReadDocument, true},
        {"user can delete", ActorUser, ActionDeleteDocument, true},
        {"user cannot read secret", ActorUser, ActionReadSecret, false},
        {"user cannot call delete tool", ActorUser, ActionCallToolDelete, false},

        {"ai_agent can read", ActorAIAgent, ActionReadDocument, true},
        {"ai_agent can call search tool", ActorAIAgent, ActionCallToolSearch, true},
        {"ai_agent cannot ingest", ActorAIAgent, ActionIngestDocument, false},
        {"ai_agent cannot delete", ActorAIAgent, ActionDeleteDocument, false},
        {"ai_agent cannot read secret", ActorAIAgent, ActionReadSecret, false},
        {"ai_agent cannot call delete tool", ActorAIAgent, ActionCallToolDelete, false},

        {"unknown actor denied", Actor("ghost"), ActionReadDocument, false},
        {"empty actor denied", Actor(""), ActionReadDocument, false},
        {"unknown action denied", ActorUser, Action("fly"), false},
    }

    for _, tc := range cases {
        t.Run(tc.name, func(t *testing.T) {
            got := Decide(tc.actor, tc.action)
            if got.Allowed != tc.want {
                t.Errorf("Decide(%q, %q).Allowed = %v, want %v (reason: %s)",
                    tc.actor, tc.action, got.Allowed, tc.want, got.Reason)
            }
            if got.Reason == "" {
                t.Errorf("Decide(%q, %q) returned empty reason", tc.actor, tc.action)
            }
        })
    }
}
