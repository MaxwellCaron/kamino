# Kamino

Kamino is a small internal VM-management application for ~100 users that wraps Proxmox with an inventory model, Discord-like ACLs/roles, request workflows, pod publishing/cloning, VNC console access, and a configurable principal provider (Active Directory or Proxmox). Kamino stores its access rules and workflows in Postgres and refreshes inventory and identity from their respective providers.

## Stack

| Layer | Technology |
|-------|-----------|
| API | Go 1.27.4 · Gin · pgx/v5 · sqlc |
| Frontend | TanStack Start · Vite · TanStack Query/Router |
| UI primitives | Shared shadcn-style package (`@workspace/ui`) |
| Tooling | Bun 1.4.4 · Turbo monorepo |
| TypeScript | `bun check` gates CI via `bun run typecheck`; TS 6 runs as a non-blocking secondary check via `bun run typecheck:stable` |

## Repository layout

```
apps/api/          Go API server
  cmd/api/         Entry point and dependency wiring
  internal/handlers/<domain>/ HTTP endpoints and colocated tests
  internal/handlers/httpx/    Shared HTTP response/session policy
  internal/handlers/vmaccess/ Shared VM access verification
  internal/handlers/inventoryview/ Inventory response presenters
  internal/proxmox/          Proxmox transport/client and status polling
  internal/proxmoxsync/      Inventory import, reconciliation, sync plans
  internal/inventory/        Inventory state and pure poolmapping
  internal/inventoryops/     Shared folder/template/deletion workflows
  internal/podnetwork/       Network profiles and subnet calculations
  internal/podnetworkallocation/ Allocation transactions and locking
  internal/podprogress/      Pod progress snapshots, reporters, subscriptions
  internal/                  Auth, authorization, principals, requests, VM actions
  database/        sqlc-generated query layer (*.sql.go — do not hand-edit)
  database/schema/ schema.sql — Postgres schema source of truth
  database/queries/ *.sql — sqlc query sources

apps/web/          TanStack Start SPA
  src/routes/      File-based TanStack Router pages (routeTree.gen.ts — do not hand-edit)
  src/components/  All application UI, grouped by area (pods, vms, inventory, ...)
  src/lib/         Functions, schemas, types, presentation metadata, API/query code
  src/hooks/       React hooks, grouped by area; generic hooks at the root

packages/ui/       Shared UI primitives exported as @workspace/ui
```

### Frontend file placement

Application files have three homes, each grouped by area and workflow:

- `components/<area>`: rendered UI, including pages, dialogs, tables, providers,
  and JSX-producing renderers. Component-local props and event handlers stay here.
- `hooks/<area>`: React hooks for data, forms, state, and UI orchestration.
  Generic hooks live directly under `hooks`. Inferred hook return types stay with
  their hooks.
- `lib/<area>`: functions, schemas, defaults, shared types, constants, presentation
  mappings, API/query definitions, and application rules. Shared HTTP transport
  lives in `lib/api`, authentication in `lib/auth`, and generic utilities in `lib`.

Keep files directly under each lib area instead of adding `api`, `utils`, or
`types` subfolders. Retain workflow folders and shared HTTP infrastructure in
`lib/api`.

Use corresponding workflow folders such as `components/pods/publish`,
`hooks/pods/publish`, and `lib/pods/publish`. Tests live beside the code they test.
There is no separate `features` folder and no nested `components` folders.
Avoid single-file folders in components, lib, and hooks; keep the file directly in its
parent until related files justify a folder.

Components consume hooks and lib. Hooks may coordinate components (for example,
rendering a toast). Lib must not import components or hooks or render JSX; icon
identifiers, style mappings, and shared context contracts may live there.
Generic UI primitives remain in `packages/ui`. Routes stay thin, importing pages
from components and loaders from lib.

Web lint checks file placement and rejects hooks under components/lib,
non-TSX helper modules under components, JSX under lib, upward lib imports,
and imports from the retired features path.

This convention combines domain grouping and colocation with one predictable UI
root. React's [file organization guidance](https://legacy.reactjs.org/docs/faq-structure.html)
allows several layouts, and shadcn's [monorepo guidance](https://ui.shadcn.com/docs/monorepo)
separates application components from shared primitives.

## Prerequisites

- **Bun** 1.4.4 (`curl -fsSL https://bun.sh/install | bash -s "bun-v1.4.4"`)
- **Go** 1.27.4
- **Portless** 0.15.7+ (`bun add --global portless`) — provides local HTTPS and automatic ports; Linux LAN mode also needs `avahi-utils` and a running Avahi daemon
- **Air** (Go live-reload; `go install github.com/air-verse/air@latest`) — required for `bun run dev` API watch mode
- **Postgres** instance reachable from the API
- **Proxmox** cluster with an API token (`kamino@pve!<token-name>`)
- **Principal provider** — required; `active_directory` or `proxmox`

## Quick start (local dev)

```bash
bun install
cp apps/api/.env.example apps/api/.env
# Edit apps/api/.env — fill in all [required] values
bun run dev
```

Open **https://kamino.local**. Portless provides HTTPS, HTTP/2, LAN discovery,
and an automatic Vite port. Vite proxies `/api` (including event streams and
VNC WebSockets) to `http://localhost:8080`; the API still runs with Air.
Set `FRONTEND_URL=https://kamino.local` in `apps/api/.env` for CORS, secure
cookies, and VNC origin checks.

The shared Portless proxy must use LAN mode (`portless proxy start --lan`).
Other LAN devices need mDNS support and must trust the Portless CA for HTTPS.
Use `portless doctor` to diagnose DNS/TLS issues.

## Docker

```bash
bun run docker:up    # builds and starts api + web containers
bun run docker:down  # stops and removes containers
```

The compose file has no Postgres service — `DATABASE_URL` must point at an existing instance. Container configuration is read from `.env.docker` at the repo root (optional; same keys as `.env.example`).

The API healthcheck endpoint is `GET /api/v1/health`.

## Development workflow

The intended fast loop is `bun run dev` on a **dedicated internal dev
VM/workstation** — not a Kubernetes control-plane or worker node. Use the
existing Bun 1.4.4, Go 1.27.4, and Air prerequisites above.

```
dedicated dev VM/workstation (bun run dev, hot reload)
  -> commit/push development
  -> reusable API/web CI
  -> dev GHCR images (kamino-dev-api, kamino-dev-web)
  -> Argo CD kamino-dev integration environment
  -> merge development to main
  -> production images and Argo rollout
```

- Checkout `development`. Open **https://kamino.local** as documented under Quick start.
- `apps/api/.env` must point to **isolated** development dependencies: a
  separate Postgres database, a non-production Proxmox scope, a distinct
  `JWT_SECRET`, and test LDAP OUs/credentials when AD is enabled. Never copy
  the production environment file.
- Keep the Portless LAN proxy internal (VPN/LAN/firewall). It supplies the
  stable HTTPS origin for secure cookies, CORS, and VNC WebSockets.
- `bun run dev` is for rapid single-developer iteration. The Argo CD
  `kamino-dev` environment is where built container images, nginx, Istio
  routing, TLS, namespace configuration, and rollout behavior are validated
  before production.
- Routine work may be committed directly to `development`. The CD workflow
  calls the reusable API and web validation first and publishes dev images only
  when both pass. Larger changes may use pull requests into `development`.
- Do not run the hot-reload API and the Kubernetes dev API concurrently against
  the same Kamino database. Both processes would attempt to recover the same operations.

## Kubernetes / Argo CD

Kustomize manifests for k3s with Istio, plus Argo CD Application definitions
for both production (`kamino`) and development (`kamino-dev`), live under
`deploy/`. See [`deploy/k8s/README.md`](deploy/k8s/README.md) for database,
cluster-only Secret, TLS, and deployment prerequisites for each environment.

## Commands

### Root (run from repo root)

| Command | Purpose |
|---------|---------|
| `bun install` | Install all workspace dependencies |
| `bun run dev` | Start API + web in watch mode |
| `bun run build` | Production build (all workspaces) |
| `bun run test` | Run all tests |
| `bun run lint` | Lint all workspaces |
| `bun run typecheck` | TypeScript type-check all workspaces |
| `bun run format` | Format all workspaces |
| `bun run docker:up` | Build and start Docker containers |
| `bun run docker:down` | Stop and remove Docker containers |

### API (run from `apps/api/`)

| Command | Purpose |
|---------|---------|
| `go build ./cmd/api` | Compile the API binary |
| `go test ./...` | Run Go tests |
| `sqlc generate` | Regenerate database query code from SQL sources |

## Configuration

All configuration is loaded from environment variables (or `apps/api/.env`). Copy `apps/api/.env.example` to get started.

| Variable | Required | Default | Purpose |
|----------|----------|---------|---------|
| `DATABASE_URL` | yes | — | Postgres connection string |
| `JWT_SECRET` | yes | — | Signing key for JWT tokens |
| `PROXMOX_URL` | yes | — | Proxmox API base URL |
| `PROXMOX_TOKEN_ID` | yes | — | Proxmox API token ID |
| `PROXMOX_TOKEN_SECRET` | yes | — | Proxmox API token secret |
| `PROXMOX_NODES` | yes | — | Comma-separated Proxmox node names |
| `PROXMOX_SPICE_PROXY_HOST` | no | `PROXMOX_URL` hostname | Client-reachable Proxmox SPICE proxy hostname or IP literal (no scheme or port; native clients use TCP 3128) |
| `PROXMOX_INSECURE` | no | `false` | Skip TLS verification (lab only) |
| `PROXMOX_INITIAL_SYNC_ENABLED` | no | `true` | Run Proxmox Sync All at startup; it does not control the mandatory deployment CronJob |
| `PRINCIPAL_PROVIDER` | yes | — | `active_directory` or `proxmox` |
| `PRINCIPAL_INITIAL_SYNC_ENABLED` | no | `true` | Run the startup principal sync for the selected provider; it does not control the mandatory deployment CronJob |
| `PRINCIPAL_BOOTSTRAP_ADMIN_GROUP` | no | — | Initial admin group seed: AD DN in AD mode, Proxmox group ID in Proxmox mode |
| `PROXMOX_AUTH_REALM` | no | `pve` | Default Proxmox realm for login and managed users when `PRINCIPAL_PROVIDER=proxmox` |
| `PROXMOX_MANAGED_USER_REALM` | no | `PROXMOX_AUTH_REALM` | Realm appended to bare usernames created through Kamino in Proxmox mode |
| `PORT` | no | `:8080` | API listen address |
| `FRONTEND_URL` | no | `http://localhost:3000` | Allowed CORS origin |
| `TRUSTED_PROXY_CIDRS` | no | — | Comma-separated CIDRs of reverse proxies allowed to set `X-Forwarded-For`; unset trusts none |
| `LDAP_URL` | when AD | — | LDAP server URL (required when `PRINCIPAL_PROVIDER=active_directory`) |
| `LDAP_BIND_DN` | when AD | — | Service account DN |
| `LDAP_BIND_PASSWORD` | when AD | — | Service account password |
| `LDAP_SEARCH_BASE_DN` | when AD | — | LDAP search base |
| `LDAP_USER_OU` | when AD | — | Full DN of the OU subtree searched for users during principal sync (required when `PRINCIPAL_PROVIDER=active_directory`) |
| `LDAP_GROUP_OU` | when AD | — | Full DN of the OU subtree searched for groups during principal sync (required when `PRINCIPAL_PROVIDER=active_directory`) |
| `LDAP_INSECURE` | no | `false` | Skip TLS verification (lab only) |
| `TEMPLATES_FOLDER_ITEM_ID` | no | root-level `Templates` folder | Inventory folder ID pinning the Templates library used for pod creation; library templates are listed and cloned without source-folder ACL access |
| `VM_TEMPLATES_FOLDER_ITEM_ID` | no | `TEMPLATES_FOLDER_ITEM_ID` | Optional template-library override for Create VM; configured library templates are available as clone sources without source-folder ACL access |
| `POD_ROUTER_TEMPLATE_ITEM_ID` | no | — | Proxmox item ID of router template for pod cloning |
| `POD_ROUTER_WAIT_TIMEOUT` | no | `5m` | Timeout for clone-time router readiness checks |
| `PERSONAL_PODS_ENABLED` | no | `false` | Enables personal pod status, requests, and provisioning; when enabled, a standard or personal router template must be configured |
| `PERSONAL_POD_ROUTER_TEMPLATE_ITEM_ID` | no | `POD_ROUTER_TEMPLATE_ITEM_ID` | Optional router template override for personal pods |
| `POD_PUBLISH_VMID_MIN` | no | `1000` | First VMID available for publish/template-preparation clones (inclusive) |
| `POD_PUBLISH_VMID_MAX` | no | `1999` | Last VMID available for publish/template-preparation clones (inclusive) |
| `POD_CLONE_VMID_MIN` | no | `2000` | First VMID available for catalog clone/reclone operations (inclusive) |
| `POD_CLONE_VMID_MAX` | no | `9999` | Last VMID available for catalog clone/reclone operations (inclusive) |
| `POD_DEV_VMID_MIN` | no | `10000` | First VMID available for development pod creation (inclusive) |
| `POD_DEV_VMID_MAX` | no | `19999` | Last VMID available for development pod creation (inclusive) |
| `PERSONAL_POD_VMID_MIN` | no | `20000` | First VMID available for personal pod router clones (inclusive) |
| `PERSONAL_POD_VMID_MAX` | no | `20999` | Last VMID available for personal pod router clones (inclusive) |
| `VM_OPERATION_CONCURRENCY` | no | `2` | Maximum concurrent heavyweight VM clone, template-conversion, and delete/cleanup operations per API process across pod and ordinary VM workflows (accepted range `1`–`8`). Use `1` to roll back to fully serial work. Effective cluster-wide maximum is this value times API replicas; Kamino's VMID allocator and current deployment assume one API replica. Raise above `2` only after observing Proxmox task duration, storage latency/IOPS, and failure/cleanup logs under representative workloads. VM power remains independently controlled by `VM_POWER_CONCURRENCY`. Manager clone, delete, and reclone bulk actions each admit up to five complete workflows in the browser; these API operation and power settings remain the authoritative per-process Proxmox limits. |
| `VM_POWER_CONCURRENCY` | no | `6` | Maximum concurrent Proxmox power tasks per API process (accepted range `1`–`20`), including automatic pod-router starts during provisioning as well as user-initiated VM power actions. Use `1` to roll back to fully serial power actions. Effective cluster-wide maximum is this value times API replicas; the current deployment assumes one API replica. Raise to `10` only after observing task duration, node CPU/memory, storage latency/IOPS, and failures under representative workloads. |
| `VM_POWER_TASK_TIMEOUT` | no | `5m` | Positive duration bounding how long the API drains an accepted Proxmox power task after the HTTP client disconnects, including automatic pod-router power tasks started during provisioning. |

Clone target networking, allocation ranges, WAN subnets, cloud-init storage,
and default/personal assignments are stored in Postgres and managed from
**Admin → SDN → Pod Clone Targets**. A new installation starts without clone
targets; create and assign them before enabling the corresponding workflows.

Interrupted pod operations retain their member checkpoints and reservations.
Administrators can review them on the published pods page. Check the recorded
VMIDs, identities and Proxmox tasks, reconcile any partial resources, and
resolve the review before retrying. Recovery assumes a single API replica.

### VMID allocation ranges

Each pod workflow draws VMIDs from its own configured inclusive range. All four
ranges must be pairwise non-overlapping and within the Proxmox VMID bounds
(100–999999999). Kamino validates this at startup.

- Bounds are **inclusive**.
- Ranges must **not overlap** each other.
- Existing VMs inside a configured range are **skipped**, not rejected.
- Free IDs within one bulk operation **need not be contiguous**.
- Ordinary VM create/clone (not pod workflows) continues using Proxmox
  `nextid` and is not constrained to these ranges.
- An **in-process mutex** serialises VMID selection; this design assumes one
  Kamino API replica. Before increasing replicas, replace the mutex with a
  cross-process coordination mechanism.
- **Direct Proxmox activity is safe**: if a VM is created directly in Proxmox
  after Kamino's snapshot is taken, the resulting create-conflict is detected
  and Kamino retries with the next candidate automatically.
- Inventory current VMIDs before adopting custom ranges to avoid accidental
  overlap with existing machines.

Each clone target defines its own inclusive network-number range in the admin
dashboard. Managers choose a compatible target when creating a development pod;
the target marked **Default** is preselected. Personal pods use the target marked
**Personal**. A newly published pod inherits its development target unless the
manager selects another one, and later target changes apply only to future
clones. Every active network number remains globally unique across published,
development, and personal allocations (enforced by the database), even when
configured target ranges overlap.

Network identity settings on a clone target cannot be changed while the target
is referenced. Create a new target and assign it to the published pod to move
future clones to different VNets; development pods and existing clones remain on
their original targets.

Development and published pod routers clone directly from
`POD_ROUTER_TEMPLATE_ITEM_ID`; publishing snapshots only non-router VMs.

### Pod router networking

Kamino uses the shared, pre-created, VLAN-aware Proxmox VNets configured on each
clone target instead of generating one VNet per pod. The allocated
`network_number` becomes the inner
(access/802.1Q) VLAN tag Kamino applies to every internal NIC — for example,
pod network `24` uses `bridge=pod,tag=24` on every LAN-facing NIC. Pods stay
isolated from each other because every VM sharing one pod's tag is the only
traffic Proxmox forwards within that tag on the shared VNet; a LAN+DMZ router
uses `bridge=pod,tag=24` on its LAN NIC and `bridge=dmz,tag=24` on its DMZ
NIC, and the two segments remain isolated because they sit on different
outer VNets. Every pod router can safely reuse the profile's fixed internal LAN
(`192.168.1.0/24`) — only the external (WAN) `/24`, derived from the clone
target's `/16`, differs per allocated network number. The router NATs between
the two, preserving the workload's host octet:

| | Development (network `199`) | Published clone (network `24`) |
|---|---|---|
| WAN subnet | `172.16.199.0/24` | `172.16.24.0/24` |
| LAN subnet (both) | `192.168.1.0/24` | `192.168.1.0/24` |
| LAN VNet + inner VLAN tag (both) | `pod`, tag `199` | `pod`, tag `24` |
| Workload at `192.168.1.50` | reachable at `172.16.199.50` | reachable at `172.16.24.50` |

Configure workload guests once, as `192.168.1.<host>/24` with gateway
`192.168.1.1` — Kamino does not rewrite addressing inside guests, so existing
VMs must be readdressed to this LAN (then republished/recloned) before this
networking model takes effect for them. Guests see ordinary untagged
Ethernet: Kamino sets the VLAN tag on the Proxmox NIC (access mode), not
inside the guest, so no guest-side VLAN interface or trunk is required.

Supported automated profiles:

| Profile | Key | Router NICs | Workload segments | Notes |
|---|---|---|---|---|
| LAN Router | `lan-router-v1` (default) | WAN `net0` (untagged, preserved), LAN `net1` (target LAN VNet, tag `N`), `net2` link-down | one LAN on the target LAN VNet, tag `N` | target WAN `/24` ↔ `192.168.1.0/24` 1:1 prefix NAT |
| LAN + DMZ Router | `lan-dmz-router-v1` | WAN `net0` (untagged, preserved), LAN `net1` (target LAN VNet, tag `N`), DMZ `net2` (target DMZ VNet, tag `N`) | explicit LAN or DMZ per workload | target WAN `/24` ↔ `10.0.50.0/24` 1:1 prefix NAT |

The router template must expose `net0`, `net1`, and `net2` for the DMZ profile.
DMZ workloads must use static `10.0.50.<host>/24` addresses with gateway
`10.0.50.1`; each host is reachable at `172.16.<N>.<host>`. Kamino validates
segment assignment and Proxmox NIC attachment, not guest OS addressing.

Generic ISO-created and template-cloned workload VMs placed inside a
personal, development, or published-clone pod folder always inherit that
pod's allocation tag; the server derives the tag and allowed bridges from
the destination folder and ignores any VLAN tag the client submits. LAN+DMZ
pods let ISO creation choose only the pod's LAN or DMZ VNet, and the tag
stays locked either way. This creation default applies to every caller,
including managers and administrators — there is no override at creation
time. Only a manager or administrator may change an existing VM's tag
afterward, through the hardware editor. An ordinary hardware save from
anyone else preserves each existing NIC's current server-side tag exactly,
including a prior manager-set override or untagged value, and assigns the
pod's allocation tag only to a newly added NIC.

## Security notes

- Keep real credentials only in untracked `.env*` files (`.env`, `.env.docker`). Never commit them.
- Generate `JWT_SECRET` with `openssl rand -base64 32`.
- Leave `PROXMOX_INSECURE` and `LDAP_INSECURE` as `false` outside isolated lab environments.

## Operations

### Resource ownership

| Owner | Authoritative data | How Kamino uses it |
|---|---|---|
| Proxmox | Guest identity, location, configuration, template flag, pool membership, networks and tasks | API mutations go to Proxmox. Inventory sync reads observed state into Postgres. Power and network availability come from Proxmox. |
| Configured principal provider | Users, groups, profile data, enabled status and membership | Kamino refreshes the local directory from Active Directory or Proxmox and checks local authorization against active principals. |
| Kamino (Postgres) | Inventory folders, ACLs, folder-to-pool bindings, pod catalog and membership, clone targets, reservations, approvals, request events and audit history | Local joins connect these records to the provider resources they depend on. |

### Inventory synchronization and placement

Startup (when enabled), the deployment’s 30-minute CronJob and the administrator’s **Sync All** use the same inventory importer. It reads guest configurations, compares identity, and updates the local projection. A verified migration keeps the same inventory item and ACLs. An identity conflict blocks automatic rebinding. Missing guests with local dependencies remain available for review. Removal requires both an absent guest configuration and confirmation that the VMID is absent cluster-wide. An incomplete scan preserves uncertain records.

An inventory folder controls ACL inheritance. An administrator can bind a folder to an existing Proxmox pool or explicitly create its suggested pool. New guests provisioned in that folder use the closest bound ancestor. Newly discovered guests enter the folder explicitly bound to their observed pool, or the inventory root when none matches. Later changes to a guest’s pool update the observation and preserve its local parent. If a standalone create or clone succeeds and its inventory write fails, Sync All can rediscover the guest. Check its folder and inherited permissions after recovery. Folder renames and moves affect the local tree. Folder deletion may remove a pool explicitly created for that folder once empty. An externally supplied pool is retained.

The SDN page shows configured and running VNets. Saving stages a provider change. Applying waits for the Proxmox reload task. Provisioning uses the running network configuration.

### Principal synchronization

The selected provider is refreshed at startup when enabled, by the deployment’s 30-minute CronJob, and from the administrator’s principal sync. Active Directory searches users under `LDAP_USER_OU` and groups under `LDAP_GROUP_OU`. A complete sync retires principals that have disappeared from the configured scope, clears their active memberships and revokes access. Historical references keep the original Kamino principal ID. A later account using the same external name receives a new Kamino identity after retirement.

### Operation recovery

Kamino records an approved inventory request and checkpoints its accepted Proxmox task ID. After interruption it checks the recorded task and reports **Outcome unconfirmed** when it cannot establish the result. It checks outstanding task IDs again without replaying the action. For pod recovery, inspect the member checkpoints and running resources before resolving an interrupted operation.

### Pod router prerequisites

Pod cloning requires the following to be configured and healthy:

| Prerequisite | Configuration | Check |
|---|---|---|
| Router template VM exists in inventory | `POD_ROUTER_TEMPLATE_ITEM_ID` | Must point to a valid template inventory item |
| At least one clone target exists | Admin → SDN → Pod Clone Targets | Create targets after first boot; Kamino does not seed placeholders |
| Default and personal workflows have targets | Clone target assignments | Mark the targets used for development/default cloning and personal pods. Either role may remain unassigned until its workflow is needed |
| Cloud-init snippets exist on Proxmox storage | Clone target key and storage | The dialog provides the generator command. Filenames are derived as `kamino-{key}-router-*` and must exist on the selected storage |
| Shared LAN VNet exists and is ready for tagged NICs | Clone target LAN VNet | Must exist, have `vlanaware=true`, and `isolate-ports=false`. Kamino validates and consumes this VNet; it never creates or mutates it |
| Shared DMZ VNet exists and is ready for tagged NICs | Clone target DMZ VNet | Same checks as the LAN VNet, required only for the LAN+DMZ profile. It must differ from the target LAN VNet |
| Configured shared VNets have distinct outer VLAN tags | All clone target VNets | Kamino rejects configured VNets that resolve to the same outer Proxmox VLAN tag on the physical bridge |
| WAN bridge and subnet are valid | Clone target WAN bridge and `/16` | The bridge or SDN VNet is attached to cloned router `net0`; each allocated network number selects one `/24` from the `/16` |
| Router template has three NICs for DMZ profile | `POD_ROUTER_TEMPLATE_ITEM_ID` | `net0` WAN, `net1` LAN, `net2` DMZ |
| LAN + DMZ router cloud-init snippets exist | Clone target key and storage | `kamino-{key}-router-lan-dmz-{network}-user-data.yaml` per network |

### Shared VNet maintenance cutover

Moving to (or reconfiguring) the shared-VNet model in a live deployment is a
maintenance operation, not a rolling change — Kamino only validates and
consumes the shared VNets assigned to clone targets; it never creates, renames,
or mutates Proxmox SDN resources, and a cutover must not silently relabel an
active legacy allocation.

1. Schedule a maintenance window and stop pod provisioning.
2. Query `pod_network_allocations` and confirm it is empty. If any row
   exists, stop — this is not an in-place migration for active
   `podNNN`/`dmzNNN` legacy VM NICs; a separate migration plan is required.
3. Verify the operator-created shared VNets exist on every node with the
   expected zones/outer tags, `vlanaware=true`, and `isolate-ports=false`.
4. Verify the shared VNets have unique outer VLAN tags, and that the
   physical switch trunk allows the resulting QinQ (outer + inner tag) and
   MTU overhead on the one physical bridge.
5. Create or update clone targets in **Admin → SDN**, then assign the Default
   and Personal roles needed by the deployment.
6. Confirm each target saves successfully against the live Proxmox VNets.
7. Provision canaries using at least two different inner tags.
8. Inspect every Proxmox NIC created by the canaries for the expected
   bridge/tag pair.
9. Verify same-pod LAN reachability, different-tag isolation, LAN/DMZ
   separation, router WAN reachability, personal-pod create/edit, cross-node
   operation, and VM migration.
10. Confirm no VM NIC still references a legacy generated VNet
    (`podNNN`/`dmzNNN`).
11. Only then delete unused legacy VNets through the operator's normal
    Proxmox process.
