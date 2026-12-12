package routes

import (
	"time"

	"github.com/MaxwellCaron/kamino/internal/auth"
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
	"github.com/MaxwellCaron/kamino/internal/middleware"
	"github.com/gin-gonic/gin"
)

func RegisterRoutes(
	r *gin.Engine,
	health *handlers.HealthHandler,
	authHandler *authhttp.AuthHandler,
	authService *auth.Service,
	sessionManager *auth.SessionManager,
	inventory *inventoryhttp.InventoryHandler,
	vnc *vmshttp.VNCHandler,
	console *vmshttp.ConsoleHandler,
	vm *vmshttp.VMHandler,
	vmCreate *vmshttp.VMCreateHandler,
	pods *podshttp.PodsHandler,
	sdn *sdnhttp.SDNHandler,
	principals *principalshttp.PrincipalsHandler,
	authz *principalshttp.AuthorizationHandler,
	events *streamshttp.EventsHandler,
	metrics *proxmoxadminhttp.MetricsHandler,
	auditHandler *audithttp.AuditHandler,
) {
	v1 := r.Group("/api/v1")
	protected := v1

	// Health endpoints for container orchestration (public, before auth middleware)
	v1.GET("/health", health.Liveness)
	v1.GET("/ready", health.Readiness)

	// Public auth endpoints
	if authHandler != nil {
		authGroup := v1.Group("/auth")
		authGroup.POST(
			"/login",
			middleware.IPRateLimit(10, time.Minute, "too many login attempts, try again later"),
			authHandler.Login,
		)
		authGroup.POST(
			"/refresh",
			middleware.RequireCSRFHeader(),
			middleware.IPRateLimit(30, time.Minute, "too many refresh attempts, try again later"),
			authHandler.Refresh,
		)
		authGroup.POST("/logout", middleware.RequireCSRFHeader(), authHandler.Logout)
	}

	// Apply auth middleware to all remaining routes when auth is configured
	if authService != nil {
		protected = v1.Group("")
		protected.Use(middleware.RequireCSRFHeader(), middleware.Auth(authService, sessionManager))
	}

	// Authenticated: current user info
	if authHandler != nil {
		protected.GET("/auth/me", authHandler.Me)
	}

	if events != nil {
		protected.GET("/events", events.Stream)
	}

	protected.GET("/inventory/tree", inventory.GetTree)
	protected.GET("/inventory/items/:id", inventory.GetItem)
	protected.GET("/access/roles", inventory.ListAccessRoles)
	protected.GET("/inventory/items/:id/acl", inventory.GetACL)
	protected.PUT("/inventory/items/:id/acl", inventory.UpdateACL)
	protected.POST("/inventory/move", inventory.MoveItem)
	protected.POST("/inventory/move/bulk", inventory.MoveItems)
	protected.POST("/inventory/folders", inventory.CreateFolder)
	protected.POST("/inventory/folders/:id/rename", inventory.RenameFolder)
	protected.PUT("/inventory/folders/:id/vm-limit", inventory.UpdateFolderVMLimit)
	protected.DELETE("/inventory/folders/:id", inventory.DeleteFolder)

	protected.GET("/vms/status", vm.GetStatuses)
	protected.POST("/inventory/vms/power", vm.PowerAction)
	protected.POST("/inventory/vms/migrate", vm.MigrateVMs)
	protected.POST("/inventory/vms/template", vm.ConvertToTemplate)
	protected.DELETE("/inventory/vms", vm.DeleteVM)
	protected.GET("/inventory/items/:id/vm/resources", vm.GetResources)
	protected.GET("/inventory/items/:id/vm/hardware", vm.GetHardware)
	protected.GET("/inventory/items/:id/vm/overview", vm.GetOverview)
	protected.POST("/inventory/items/:id/vm/rename", vm.RenameVM)
	protected.POST("/inventory/items/:id/vm/clone", vm.CloneVM)
	protected.PUT("/inventory/items/:id/vm/hardware", vm.UpdateHardware)
	protected.PUT("/inventory/items/:id/vm/notes", vm.UpdateNotes)
	protected.POST("/inventory/items/:id/vm/snapshots", vm.CreateSnapshot)
	protected.POST("/inventory/items/:id/vm/snapshots/rollback", vm.RollbackSnapshot)
	protected.GET("/inventory/items/:id/vm/snapshots", vm.GetSnapshots)
	protected.DELETE("/inventory/items/:id/vm/snapshots/:snapname", vm.DeleteSnapshot)

	protected.POST("/vms", vmCreate.CreateVM)
	protected.GET("/proxmox/nodes", vmCreate.GetNodes)
	protected.GET("/proxmox/create/options", vmCreate.GetCreateOptions)
	protected.GET("/proxmox/create/isos/:storage", vmCreate.GetCreateISOs)
	protected.GET("/proxmox/nodes/:node/storages", vmCreate.GetStorages)
	protected.GET("/proxmox/nodes/:node/storages/:storage/isos", vmCreate.GetISOs)
	protected.GET("/proxmox/nodes/:node/bridges", vmCreate.GetBridges)
	protected.GET("/proxmox/vmid/:vmid/validate", vmCreate.ValidateVMID)
	protected.GET("/proxmox/nextid", vmCreate.GetNextVMID)
	protected.GET("/proxmox/cluster/usage-history", metrics.GetClusterUsageHistory)

	if pods != nil {
		protected.GET("/pods/create/options", pods.GetCreateOptions)
		protected.GET("/pods/create/name-availability", pods.ValidateCreateName)
		protected.GET("/pods/create/progress/:id", pods.GetCreateProgress)
		protected.GET("/pods/personal", pods.GetPersonalPod)
		protected.POST("/pods/personal", pods.CreatePersonalPod)
		protected.GET("/pods/publish/options", pods.GetPublishOptions)
		protected.GET("/pods/operations/reviews", pods.ListPodOperationReviews)
		protected.POST("/pods/operations/reviews/:id/resolve", pods.ResolvePodOperationReview)
		protected.GET("/pods/published", pods.ListPublished)
		protected.POST("/pods/published", pods.SavePublished)
		protected.GET("/pods/published/progress/:id", pods.GetPublishedProgress)
		protected.GET("/pods/published/:id", pods.GetPublished)
		protected.PUT("/pods/published/:id", pods.SavePublished)
		protected.DELETE("/pods/published/:id", pods.DeletePublished)
		protected.PUT("/pods/published/:id/status", pods.UpdatePublishedStatus)
		protected.GET("/pods/published/:id/clones", pods.ListPublishedPodClones)
		protected.POST("/pods/published/:id/clones", pods.CreatePublishedPodCloneForPrincipal)
		protected.POST("/pods/published/:id/clones/:cloneID/power", pods.PowerPublishedPodClone)
		protected.POST("/pods/published/:id/clones/:cloneID/reclone", pods.ReclonePublishedPodClone)
		protected.DELETE("/pods/published/:id/clones/:cloneID", pods.DeletePublishedPodClone)
		protected.POST("/pods/published/:id/clone-actions", pods.BulkActionPublishedPodClones)
		protected.GET("/pods/clones/progress/:id", pods.GetCloneProgress)
		protected.GET("/pods/clones/progress-batches/:id", pods.GetCloneProgressBatch)
		protected.POST("/pods/clones/:id/reclone", pods.RecloneClonedPod)
		protected.POST("/pods/clones/:id/power", pods.PowerClonedPod)
		protected.DELETE("/pods/clones/:id", pods.DeleteClonedPod)
		protected.PUT("/pods/clones/:id/questions/:questionID", pods.AnswerClonedPodQuestion)
		protected.GET("/pods/question-activity", pods.ListPodQuestionActivity)
		protected.GET("/pods/catalog", pods.ListCatalog)
		protected.GET("/pods/catalog/:slug", pods.GetCatalogPod)
		protected.GET("/pods/catalog/:slug/progress", pods.GetCatalogPodProgress)
		protected.GET("/pods/catalog/:slug/clone", pods.GetCatalogPodClone)
		protected.POST("/pods/catalog/:slug/clone", pods.CloneCatalogPod)
		protected.GET("/pods/catalog/clones/summary", pods.ListCatalogCloneSummaries)
		protected.GET("/pods/router-clone/options", pods.GetRouterCloneOptions)
		protected.POST("/pods/router-clone", pods.CloneRouter)
		protected.GET("/pods/clone-targets", pods.ListPodCloneTargets)
		protected.POST("/pods/clone-targets", pods.CreatePodCloneTarget)
		protected.PUT("/pods/clone-targets/:key", pods.UpdatePodCloneTarget)
		protected.DELETE("/pods/clone-targets/:key", pods.DeletePodCloneTarget)
		protected.POST("/pods", pods.Create)
	}

	protected.POST("/sdn/apply", sdn.ApplySDN)
	protected.GET("/sdn/vnets", sdn.GetVNets)
	protected.POST("/sdn/vnets", sdn.CreateVNet)
	protected.POST("/sdn/vnets/bulk", sdn.CreateVNets)
	protected.DELETE("/sdn/vnets", sdn.DeleteVNets)
	protected.PUT("/sdn/vnets/:vnet", sdn.UpdateVNet)
	protected.GET("/sdn/zones", sdn.GetSDNZones)

	if authz != nil {
		protected.GET("/principals/groups/:id/management-access", authz.GetManagementACLForGroup)
		protected.PUT("/principals/groups/:id/management-access", authz.UpdateManagementACLForGroup)
	}

	if auditHandler != nil {
		protected.GET("/admin/audit/actions", auditHandler.List)
	}

	if principals != nil {
		protected.GET("/principals/users", principals.ListUsers)
		protected.GET("/principals/users/:id/groups", principals.GetUserGroups)
		protected.GET("/principals/groups", principals.ListGroups)
		protected.GET("/principals/groups/:id/members", principals.GetGroupMembers)
	}

	protected.POST("/inventory/items/:id/vm/vnc/proxy", vnc.PostProxy)
	protected.GET("/vnc/ws", vnc.WebSocket)

	protected.POST("/inventory/items/:id/vm/console/spice-config", console.DownloadSPICEConfig)
}
