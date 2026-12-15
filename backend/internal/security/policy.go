package security

type Actor string

const (
    ActorUser    Actor = "user"
    ActorAIAgent Actor = "ai_agent"
)

type Action string

const (
    ActionIngestDocument Action = "ingest_document"
    ActionReadDocument   Action = "read_document"
    ActionDeleteDocument Action = "delete_document"
    ActionReadSecret     Action = "read_secret"
    ActionCallToolSearch Action = "call_tool:search"
    ActionCallToolDelete Action = "call_tool:delete"
)

type Decision struct {
    Allowed bool   `json:"allowed"`
    Reason  string `json:"reason"`
}

var permissions = map[Actor]map[Action]bool{
    ActorUser: {
        ActionIngestDocument: true,
        ActionReadDocument:   true,
        ActionDeleteDocument: true,
        ActionCallToolSearch: true,
    },
    ActorAIAgent: {
        ActionReadDocument:   true,
        ActionCallToolSearch: true,
    },
}

func Decide(actor Actor, action Action) Decision {
    actorPerms, known := permissions[actor]
    if !known {
        return Decision{Allowed: false, Reason: "unknown actor (default deny)"}
    }
    if allowed, ok := actorPerms[action]; ok && allowed {
        return Decision{Allowed: true, Reason: "permission granted by policy"}
    }
    return Decision{Allowed: false, Reason: "permission denied by policy (default deny)"}
}
