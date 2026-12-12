package main

import (
	"context"
	"fmt"

	"github.com/MaxwellCaron/kamino/internal/principals/proxmoxprincipals"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/MaxwellCaron/kamino/internal/proxmoxsync"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Server struct {
	Config            *Config
	DBPool            *pgxpool.Pool
	ProxmoxClient     *proxmox.Client
	ProxmoxImport     *proxmoxsync.InventoryImporter
	PrincipalProvider *proxmoxprincipals.Service
}

func newServer(config *Config) (*Server, error) {
	dbPool, err := pgxpool.New(context.Background(), config.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("unable to create connection pool: %w", err)
	}

	if err := dbPool.Ping(context.Background()); err != nil {
		dbPool.Close()
		return nil, fmt.Errorf("unable to ping database: %w", err)
	}

	proxmoxNodes := splitCSV(config.ProxmoxNodes)
	if len(proxmoxNodes) == 0 {
		return nil, fmt.Errorf("PROXMOX_NODES must contain at least one node")
	}

	pxClient := proxmox.NewClient(
		config.ProxmoxURL,
		config.ProxmoxTokenID,
		config.ProxmoxTokenSecret,
		config.ProxmoxInsecure,
		proxmoxNodes,
	)
	pxClient.SetSharedStorageNames(splitCSV(config.ProxmoxSharedStorageNames))

	pxImport := proxmoxsync.NewInventoryImporter(dbPool, pxClient)

	server := &Server{
		Config:        config,
		DBPool:        dbPool,
		ProxmoxClient: pxClient,
		ProxmoxImport: pxImport,
	}

	server.PrincipalProvider = proxmoxprincipals.NewService(dbPool, pxClient)
	return server, nil
}
