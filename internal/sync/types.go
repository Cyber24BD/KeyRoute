package sync

import "keyroute/internal/store"

// ConnectInput is the setup form submitted from Settings.
type ConnectInput struct {
	URL        string `json:"url"`
	AnonKey    string `json:"anonKey"`
	Email      string `json:"email"`
	Password   string `json:"password"`
	Passphrase string `json:"passphrase"`
}

// SessionMember is one PC that joined a sync session.
type SessionMember struct {
	DeviceID   string `json:"deviceId"`
	DeviceName string `json:"deviceName"`
	JoinedAt   string `json:"joinedAt"`
	LeftAt     string `json:"leftAt"`
	Active     bool   `json:"active"`
	IsThisPC   bool   `json:"isThisPc"`
}

// SessionInfo describes a named sync session room.
type SessionInfo struct {
	ID         string          `json:"id"`
	Code       string          `json:"code"`
	Name       string          `json:"name"`
	MaxDevices int             `json:"maxDevices"`
	Status     string          `json:"status"`
	CreatedAt  string          `json:"createdAt"`
	ClosedAt   string          `json:"closedAt"`
	Members    []SessionMember `json:"members,omitempty"`
}

// SyncResult summarizes one completed sync run.
type SyncResult struct {
	Pulled   int    `json:"pulled"`
	Pushed   int    `json:"pushed"`
	Applied  int    `json:"applied"`
	LastSync string `json:"lastSync"`
}

// SyncStatus is shown on the Dashboard and Settings screens.
type SyncStatus struct {
	Configured      bool                `json:"configured"`
	Syncing         bool                `json:"syncing"`
	URL             string              `json:"url"`
	Email           string              `json:"email"`
	UserID          string              `json:"userId"`
	DeviceID        string              `json:"deviceId"`
	DeviceName      string              `json:"deviceName"`
	LastSyncAt      string              `json:"lastSyncAt"`
	LastAttemptAt   string              `json:"lastAttemptAt"`
	LastError       string              `json:"lastError"`
	PendingChanges  int                 `json:"pendingChanges"`
	Session         *SessionInfo        `json:"session,omitempty"`
	SessionUsage    []store.DeviceUsage `json:"sessionUsage,omitempty"`
	LifetimeByDevice []store.DeviceUsage `json:"lifetimeByDevice,omitempty"`
}
