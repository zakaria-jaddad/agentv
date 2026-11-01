package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/zakaria-jaddad/agentv/internal/agentv"
	"github.com/zakaria-jaddad/agentv/internal/backend"
	"github.com/zakaria-jaddad/agentv/internal/bridge"
	"github.com/zakaria-jaddad/agentv/internal/config"
	"github.com/zakaria-jaddad/agentv/internal/manager"
)

func main() {
	log.Println("Process id: ", os.Getegid())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var confpath string
	flag.StringVar(&confpath, "config", "/etc/agentv/agentv.yml", "Configuration file path")
	flag.Parse()

	// Load agentv configuration
	conf, err := config.Load(confpath)
	if err != nil {
		log.Fatal(err)
	}

	// Validate Configuration
	if err := conf.Validate(); err != nil {
		log.Fatal(err)
	}

	// Creating Agent Object
	agent := agentv.New(conf.Agent.Name)
	err = agent.DiscoverSystemInfo()
	if err != nil {
		log.Fatal(err)
	}

	// Create runtime directory for the socket file
	runtimeDir, err := config.RuntimeDir()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(runtimeDir, 0700); err != nil {
		log.Fatalf("create runtime directory: %v", err)
	}

	stateDir, err := config.StateDir()
	if err != nil {
		log.Fatal(err)
	}

	conf.Socket = filepath.Join(runtimeDir, "agentv.sock")
	log.Printf("AgentV socket: %s", conf.Socket)

	// Generate a Vector config with the same socket path.
	generatedConfig, err := conf.PrepareVectorConfig(
		conf.Vector.Config,
		runtimeDir,
		stateDir,
		conf.Socket,
	)
	if err != nil {
		log.Fatal(err)
	}
	conf.Vector.Config = generatedConfig
	log.Printf("Vector generated config: %s", conf.Vector.Config)

	// TODO: Get config from the  Authentication Response
	log.Printf("Agent starting: %s on %s (%s/%s)",
		agent.Name, agent.Hostname, agent.OS, agent.Architecture)
	backendClient := backend.NewClient(conf.Backend.URL, conf.Token)
	log.Printf("Authenticating with backend: %s", conf.Backend.URL)

	auth, err := backendClient.AuthenticateWithRetry(agent, ctx)
	if err != nil {
		log.Fatalf("%v", err)
	}
	log.Printf("Agent Authenticated as %d\n", auth.Data.AgentId)

	agent.Id = auth.Data.AgentId

	log.Printf("Preparing backend connection: %s", auth.Data.SocketURL)
	if err := backendClient.Connect(auth.Data.SocketURL, auth.Data.AgentId); err != nil {
		log.Fatalf("%v", err)
	}

	log.Printf("Creating A Unix Socket: %s\n", conf.Socket)
	bridgeServer := bridge.NewServer(conf.Socket)

	log.Printf("Starting A Unix Socket: %s\n", conf.Socket)
	if err := bridgeServer.Start(ctx); err != nil {
		log.Fatalf("%v", err)
	}
	log.Printf("Unix Socket Listening On: %s\n", conf.Socket)

	manager := manager.New(agent, conf, backendClient, bridgeServer)

	if err := manager.RegisterEvents(); err != nil {
		log.Fatalf("Register agent commands: %v", err)
	}

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigChan)

	// Start manager (Vector runs in background automatically)
	if err := manager.Start(ctx); err != nil {
		if stopErr := manager.Stop(); stopErr != nil {
			log.Printf("Cleanup failed: %v", stopErr)
		}
		log.Fatalf("Failed to start manager: %v", err)
	}
	if err := backendClient.Open(); err != nil {
		if stopErr := manager.Stop(); stopErr != nil {
			log.Printf("Cleanup failed: %v", stopErr)
		}
		log.Fatalf("Open backend connection: %v", err)
	}

	select {
	case <-sigChan:
	case <-manager.ShutdownRequested():
	}

	// Graceful shutdown
	log.Println("Shutting down...")
	if err := manager.Stop(); err != nil {
		log.Printf("Error during shutdown: %v", err)
	}
}
