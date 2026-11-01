package backend

import (
	"net/http"
	"sync"

	"github.com/zishang520/socket.io/clients/socket/v3"
)

type Client struct {
	baseURL           string
	installationToken string
	httpClient        *http.Client

	socket            *socket.Socket
	connectionChanges chan struct{}
	commandMu         sync.Mutex
	commandBusy       bool
	closing           bool
	commandWG         sync.WaitGroup
}

func NewClient(baseURL string, installationToken string) *Client {
	return &Client{
		baseURL:           baseURL,
		installationToken: installationToken,
		httpClient:        &http.Client{},
		connectionChanges: make(chan struct{}, 1),
	}
}
