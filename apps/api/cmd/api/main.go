package main

import (
	"context"
	"log"
	"os"
	"strings"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/audit"
	"github.com/MaxwellCaron/kamino/internal/auth"
	"github.com/MaxwellCaron/kamino/internal/authorization"
	"github.com/MaxwellCaron/kamino/internal/handlers"
	audithttp "github.com/MaxwellCaron/kamino/internal/handlers/audit"
	authhttp "github.com/MaxwellCaron/kamino/internal/handlers/auth"
	inventoryhttp "github.com/MaxwellCaron/kamino/internal/handlers/inventory"
	podshttp "github.com/MaxwellCaron/kamino/internal/handlers/pods"
	principalshttp "github.com/MaxwellCaron/kamino/internal/handlers/principals"
	proxmoxadminhttp "github.com/MaxwellCaron/kamino/internal/handlers/proxmoxadmin"
	sdnhttp "github.com/MaxwellCaron/kamino/internal/handlers/sdn"
	streamshttp "github.com/MaxwellCaron/kamino/internal/handlers/streams"
	vmshttp "github.com/MaxwellCaron/kamino/internal/handlers/vms"
	"github.com/MaxwellCaron/kamino/internal/inventory"
	"github.com/MaxwellCaron/kamino/internal/middleware"
	"github.com/MaxwellCaron/kamino/internal/nativeinventory"
	"github.com/MaxwellCaron/kamino/internal/personalpods"
	"github.com/MaxwellCaron/kamino/internal/podnetwork"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/MaxwellCaron/kamino/internal/proxmox/vmstatus"
	"github.com/MaxwellCaron/kamino/internal/requestarchive"
	"github.com/MaxwellCaron/kamino/internal/routes"
	"github.com/MaxwellCaron/kamino/internal/vmactions"
	"github.com/MaxwellCaron/kamino/internal/vmidalloc"
	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	"github.com/kelseyhightower/envconfig"
)

func init() {
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found, using environment variables from system")
	} else {
		log.Println("Loaded configuration from .env file")
	}
}
func main() {
	if len(os.Args) != 1 {
		log.Fatal("The API takes no command arguments")
	}
	var config Config
	if err := envconfig.Process("", &config); err != nil {
		log.Fatalf("Failed to process environment configuration: %v", err)
	}
	spiceProxyHost, err := resolveSPICEProxyHost(config.ProxmoxURL, config.ProxmoxSPICEProxyHost)
	if err != nil {
		log.Fatalf("Invalid SPICE proxy host configuration: %v", err)
	}
	config.ProxmoxSPICEProxyHost = spiceProxyHost
	routerCloneConfig, err := buildPodRouterCloneConfig(&config)
	if err != nil {
		log.Fatalf("Invalid pod router clone configuration: %v", err)
	}
	networkCatalog, err := podnetwork.NewCatalog()
	if err != nil {
		log.Fatalf("Invalid pod network catalog: %v", err)
	}
	vmidRangeConfig, err := buildVMIDRangeConfig(&config)
	if err != nil {
		log.Fatalf("Invalid VMID range configuration: %v", err)
	}
	vmOperationConfig, err := buildVMOperationConfig(&config)
	if err != nil {
		log.Fatalf("Invalid VM operation concurrency configuration: %v", err)
	}
	vmPowerConfig, err := buildVMPowerConfig(&config)
	if err != nil {
		log.Fatalf("Invalid VM power configuration: %v", err)
	}

	// Initialize server with all dependencies
	server, err := newServer(&config)
	if err != nil {
		log.Fatalf("Failed to initialize server: %v", err)
	}
	defer server.DBPool.Close()

	inventoryNotifier := inventory.NewNotifier(server.DBPool)
	go inventoryNotifier.Start(context.Background())
	vmStatusNotifier := vmstatus.NewNotifier(server.ProxmoxClient)
	serviceCtx := proxmox.WithServiceCredentials(context.Background())
	go vmStatusNotifier.Start(serviceCtx)

	protectedACLPrincipalIDs, err := server.PrincipalProvider.BootstrapGroupReference(context.Background(), strings.TrimSpace(config.PrincipalBootstrapAdminGroup))
	if err != nil {
		log.Fatalf("Configure Kamino administration group: %v", err)
	}
	authzService := authorization.NewService(server.DBPool, protectedACLPrincipalIDs)
	// Initialize handlers
	inventoryService := inventory.NewService(
		server.DBPool,
		inventoryNotifier,
		protectedACLPrincipalIDs,
	)

	native := nativeinventory.New(server.ProxmoxClient, server.DBPool)
	inventoryService.Native = native
	authzService.Native = native
	authzService.RealmMembership = server.PrincipalProvider.Membership
	auditService := audit.NewService(server.DBPool)
	go auditService.StartRetention(context.Background())
	inventoryHandler := &inventoryhttp.InventoryHandler{
		Native:             native,
		Service:            inventoryService,
		Notifier:           inventoryNotifier,
		PX:                 server.ProxmoxClient,
		Authz:              authzService,
		Audit:              auditService,
		PodVMAddressReader: database.New(server.DBPool),
		NetworkCatalog:     networkCatalog,
	}
	vncHandler := vmshttp.NewVNCHandler(server.ProxmoxClient, config.FrontendURL)
	vncHandler.Authz = authzService
	consoleHandler := &vmshttp.ConsoleHandler{
		PX:             server.ProxmoxClient,
		Authz:          authzService,
		SPICEProxyHost: config.ProxmoxSPICEProxyHost,
	}
	vmActionExecutor := vmactions.NewExecutor(
		server.ProxmoxClient,
		inventoryService,
		vmStatusNotifier,
		vmOperationConfig,
		vmPowerConfig,
	)
	vmActionClaims := vmactions.NewClaims(server.DBPool)
	podCloneClaims := vmactions.NewPodCloneClaims(server.DBPool, server.PrincipalProvider.CloneOwnerIDs)
	templatesFolderItemID, err := parseOptionalUUID(server.Config.TemplatesFolderItemID)
	if err != nil {
		log.Fatalf("Invalid TEMPLATES_FOLDER_ITEM_ID: %v", err)
	}
	vmTemplatesFolderItemID, err := resolveVMTemplatesFolderItemID(
		server.Config.VMTemplatesFolderItemID,
		templatesFolderItemID,
	)
	if err != nil {
		log.Fatalf("Invalid VM_TEMPLATES_FOLDER_ITEM_ID: %v", err)
	}
	vmHandler := &vmshttp.VMHandler{
		PX: server.ProxmoxClient,

		Service: inventoryService,
		Authz:   authzService,
		Actions: vmActionExecutor,
		Claims:  vmActionClaims,
		Audit:   auditService,

		NetworkScopeReader: database.New(server.DBPool),
		NetworkCatalog:     networkCatalog,
	}
	vmidAllocator := vmidalloc.New(server.ProxmoxClient, database.New(server.DBPool))
	vmHandler.Allocator = vmidAllocator
	vmCreateHandler := &vmshttp.VMCreateHandler{
		PX: server.ProxmoxClient,

		Service:               inventoryService,
		Authz:                 authzService,
		Audit:                 auditService,
		Allocator:             vmidAllocator,
		TemplatesFolderItemID: vmTemplatesFolderItemID,
		TemplateLibrary:       inventoryService,
		NetworkScopeReader:    database.New(server.DBPool),
		NetworkCatalog:        networkCatalog,
	}
	routerTemplateItemID, err := parseOptionalUUID(server.Config.PodRouterTemplate)
	if err != nil {
		log.Fatalf("Invalid POD_ROUTER_TEMPLATE_ITEM_ID: %v", err)
	}
	personalPodRouterTemplateItemID, err := resolvePersonalPodRouterTemplateItemID(
		server.Config.PersonalPodsEnabled,
		server.Config.PersonalPodRouterTemplateItemID,
		routerTemplateItemID,
	)
	if err != nil {
		log.Fatalf("Invalid personal pod configuration: %v", err)
	}
	podsFolderItemID, err := parseOptionalUUID(server.Config.PodsFolderItemID)
	if err != nil {
		log.Fatalf("Invalid PODS_FOLDER_ITEM_ID: %v", err)
	}
	personalPodsFolderItemID, err := parseOptionalUUID(server.Config.PersonalPodsFolderItemID)
	if err != nil {
		log.Fatalf("Invalid PERSONAL_PODS_FOLDER_ITEM_ID: %v", err)
	}
	podsHandler := &podshttp.PodsHandler{
		PX:                              server.ProxmoxClient,
		Importer:                        server.ProxmoxImport,
		Service:                         inventoryService,
		Authz:                           authzService,
		DB:                              server.DBPool,
		Actions:                         vmActionExecutor,
		RouterTemplateItemID:            routerTemplateItemID,
		PersonalPodRouterTemplateItemID: personalPodRouterTemplateItemID,
		RouterCloneConfig:               routerCloneConfig,
		NetworkCatalog:                  networkCatalog,
		Audit:                           auditService,
		TemplatesFolderItemID:           templatesFolderItemID,
		PodsFolderItemID:                podsFolderItemID,
		PersonalPodsFolderItemID:        personalPodsFolderItemID,
		Allocator:                       vmidAllocator,
		PublishVMIDRange:                vmidRangeConfig.Publish,
		CloneVMIDRange:                  vmidRangeConfig.Clone,
		DevVMIDRange:                    vmidRangeConfig.Dev,
		PersonalVMIDRange:               vmidRangeConfig.Personal,
		PodCloneClaims:                  podCloneClaims,
		VMActionClaims:                  vmActionClaims,
	}
	personalPodRuntime := podshttp.NewPersonalPodRuntime(podsHandler)
	podsHandler.PersonalPods = personalpods.NewService(
		server.Config.PersonalPodsEnabled,
		server.DBPool,
		inventoryService,
		auditService,
		personalPodRuntime,
	)
	sdnHandler := &sdnhttp.SDNHandler{
		Queries: database.New(server.DBPool),
		PX:      server.ProxmoxClient,
		Authz:   authzService,
		Audit:   auditService,
	}
	metricsHandler := &proxmoxadminhttp.MetricsHandler{PX: server.ProxmoxClient, Authz: authzService}
	auditHandler := &audithttp.AuditHandler{
		Audit: auditService,
		Authz: authzService,
	}
	authzHandler := &principalshttp.AuthorizationHandler{Authz: authzService, Audit: auditService}
	go requestarchive.Reconcile(serviceCtx, server.DBPool, server.ProxmoxClient, auditService)

	if swept, err := inventoryService.SweepExpiredFolderVMCapacityReservations(context.Background()); err != nil {
		log.Printf("Expired capacity reservation sweep failed: %v", err)
	} else if swept > 0 {
		log.Printf("Swept %d expired folder VM capacity reservation(s)", swept)
	}

	if err := podsHandler.RecoverPodOperations(serviceCtx); err != nil {
		log.Fatalf("Recover interrupted pod operations: %v", err)
	}

	// Clear claims stranded by the previous process; Kamino currently supports one API replica.
	if cleared, err := podCloneClaims.ClearAll(context.Background()); err != nil {
		log.Printf("Stranded pod clone claim recovery failed: %v", err)
	} else if cleared > 0 {
		log.Printf("Recovered %d stranded pod clone claim(s)", cleared)
	}

	if swept, err := vmActionClaims.SweepStale(context.Background(), vmactions.VMActionClaimStaleAge); err != nil {
		log.Printf("Stale VM action claim sweep failed: %v", err)
	} else if swept > 0 {
		log.Printf("Swept %d stale VM action claim(s)", swept)
	}
	go vmActionClaims.StartRecovery(context.Background())

	eventsHandler := &streamshttp.EventsHandler{
		PodProgress:       &podsHandler.Progress,
		InventoryNotifier: inventoryNotifier,
		VMNotifier:        vmStatusNotifier,
		Authz:             authzService,
	}

	authService, err := auth.NewService(server.Config.JWTSecret)
	if err != nil {
		log.Fatal(err)
	}

	sessionManager := auth.NewSessionManager(server.DBPool)
	go sessionManager.StartCleanup(context.Background())
	eventsHandler.Sessions = sessionManager
	vncHandler.Sessions = sessionManager

	authHandler := &authhttp.AuthHandler{
		Auth:         authService,
		Sessions:     sessionManager,
		PX:           server.ProxmoxClient,
		Directory:    server.PrincipalProvider,
		DefaultRealm: config.ProxmoxAuthRealm,
		Authz:        authzService,
		CookieSecure: strings.HasPrefix(server.Config.FrontendURL, "https://"),
	}

	principalsHandler := &principalshttp.PrincipalsHandler{
		Directory: server.PrincipalProvider,
		Authz:     authzService,
	}

	r := gin.Default()
	if err := r.SetTrustedProxies(server.Config.TrustedProxyCIDRs); err != nil {
		log.Fatalf("invalid TRUSTED_PROXY_CIDRS: %v", err)
	}
	r.Use(middleware.CORS(server.Config.FrontendURL))

	healthHandler := &handlers.HealthHandler{DB: server.DBPool}

	// Register all API routes
	routes.RegisterRoutes(
		r,
		healthHandler,
		authHandler,
		authService,
		sessionManager,
		inventoryHandler,
		vncHandler,
		consoleHandler,
		vmHandler,
		vmCreateHandler,
		podsHandler,
		sdnHandler,
		principalsHandler,
		authzHandler,
		eventsHandler,
		metricsHandler,
		auditHandler,
	)

	r.Run(config.Port)
}
