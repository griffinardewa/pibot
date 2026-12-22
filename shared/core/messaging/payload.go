package messaging

// Payload carries the optional media reference or already-prepared WhatsApp
// protobuf, along with the policy context used to authorize execution.
type Payload struct {
	Proto     []byte `json:"proto,omitempty"`
	AssetID   string `json:"assetId,omitempty"`
	Caption   string `json:"caption,omitempty"`
	MediaType string `json:"mediaType,omitempty"`
	Feature   string `json:"feature,omitempty"`
	Category  string `json:"category,omitempty"`
	Command   string `json:"command,omitempty"`
	ActorJID  string `json:"actorJid,omitempty"`
}
