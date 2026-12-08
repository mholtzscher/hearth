//go:build integration

// Package natsfixture starts isolated loopback NATS servers for HomeKit
// integration tests without importing the root module's test helpers.
package natsfixture

import (
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
)

const serverReadyTimeout = 10 * time.Second

// StartServer starts a file-backed JetStream server on loopback and registers
// its shutdown with the test's cleanup. The broker uses a fresh store so
// parallel tests cannot recover each other's streams.
func StartServer(t *testing.T) *natsserver.Server {
	t.Helper()
	server, err := natsserver.NewServer(&natsserver.Options{
		Host: "127.0.0.1", Port: -1, JetStream: true, StoreDir: t.TempDir(), NoSigs: true, NoLog: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	go server.Start()
	if !server.ReadyForConnections(serverReadyTimeout) {
		server.Shutdown()
		t.Fatal("NATS server did not become ready")
	}
	t.Cleanup(func() {
		server.Shutdown()
		server.WaitForShutdown()
	})
	return server
}
