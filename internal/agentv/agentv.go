package agentv

import (
	"os"
	"runtime"
	"time"
)

type Status string

// TODO: add this functionality
// const (
// 	StatusPending  Status = "pending"
// 	StatusActive   Status = "active"
// 	StatusDisabled Status = "disabled"
// 	StatusRevoked  Status = "revoked"
// )

type ConnectionStatus string

const (
	ConnectionDisconnected ConnectionStatus = "disconnected"
	ConnectionConnecting   ConnectionStatus = "connecting"
	ConnectionConnected    ConnectionStatus = "connected"
)

type Agentv struct {
	Id           string
	Name         string
	Hostname     string
	OS           string
	Architecture string

	Version       string
	VectorVersion string

	CreatedAt          time.Time
	LastSeenAt         time.Time
	LastConnectedAt    time.Time
	LastDisconnectedAt time.Time
}

func New(name string) *Agentv {
	return &Agentv{
		Name:      name,
		CreatedAt: time.Now(),
	}
}

func (a *Agentv) DiscoverSystemInfo() error {
	hostname, err := os.Hostname()
	if err != nil {
		return err
	}

	a.Hostname = hostname
	a.OS = runtime.GOOS
	a.Architecture = runtime.GOARCH

	return nil
}
