package model

// IncomingCallEvent mirrors the incoming_call webhook payload documented in calls.md.
type IncomingCallEvent struct {
	From        string  `json:"from"`
	StanzaID    string  `json:"stanza_id,omitempty"`
	CallID      string  `json:"call_id"`
	CallCreator string  `json:"call_creator"`
	GroupJID    *string `json:"group_jid,omitempty"`
	Notify      *string `json:"notify,omitempty"`
	Platform    *string `json:"platform,omitempty"`
	Version     *string `json:"version,omitempty"`
	Timestamp   int64   `json:"timestamp"`
	Offline     bool    `json:"offline"`
	Action      string  `json:"action"`
	Reason      *string `json:"reason,omitempty"`
}

// AcceptCallParams holds validated inputs for accepting an incoming call and optionally streaming audio.
type AcceptCallParams struct {
	From          string
	CallID        string
	AudioURL      *string
	Text          *string
	Voice         *string
	AnswerGraceMs *int64
}

// PlayCallParams holds validated inputs for placing an outgoing call that streams audio.
type PlayCallParams struct {
	To            string
	AudioURL      string
	AnswerGraceMs *int64
	Record        *bool
}

// TTSCallParams holds validated inputs for placing an outgoing call that streams synthesized speech.
type TTSCallParams struct {
	To            string
	Text          string
	Voice         *string
	AnswerGraceMs *int64
	Record        *bool
}

// RingCallParams holds validated inputs for ringing a peer.
type RingCallParams struct {
	To     string
	Kind   *string
	CallID *string
}

// TerminateCallParams holds validated inputs for terminating an active call.
type TerminateCallParams struct {
	Peer   string
	CallID string
	Reason *string
}

// CallMediaResult holds the result returned by /calls/play and /calls/tts.
type CallMediaResult struct {
	CallID       string
	To           string
	RecordingURL *string
}

// RingCallResult holds the result returned by /calls/ring.
type RingCallResult struct {
	CallID string
	To     string
}
