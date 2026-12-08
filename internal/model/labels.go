package model

// QuickReplyParams holds the fields required to upsert a WhatsApp Business quick reply.
type QuickReplyParams struct {
	ID       string
	Shortcut string
	Message  string
	Keywords []string
	Count    int32
}

// AppStateResyncReport holds the per-collection outcome of an app-state resync.
type AppStateResyncReport struct {
	Synced    []string `json:"synced"`
	Fatal     []string `json:"fatal"`
	Retryable []string `json:"retryable"`
	Skipped   []string `json:"skipped"`
	AllSynced bool     `json:"all_synced"`
}

// AutoReconnectStatus reports the session auto-reconnect preference and reconnect error counter.
type AutoReconnectStatus struct {
	Enabled    bool   `json:"enabled"`
	ErrorCount uint32 `json:"error_count" minimum:"0"`
}
