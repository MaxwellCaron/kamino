# Administrator guide

Administrators manage Kamino’s pod workflows, network targets and audit history. Proxmox controls access to each infrastructure resource.

## Principals

The Users and Groups pages show the directory and memberships visible to your Proxmox account. Make changes in the application that manages those identities. For AD-backed identities, Kamino shows the changes after Proxmox synchronizes the realm.

## Management roles

On the admin dashboard, open **Manage Kamino access** and choose a group to review its Manager and Administrator roles. Managers develop and publish pods. Administrators also manage Kamino settings and read audit history. The protected bootstrap group controls administrative delegation. Infrastructure actions require the appropriate Proxmox privileges.

## Inventory permissions

Open **Permissions** on a pool or guest. Choose an existing principal or use **New** to add a user or group. In **Customize Permissions**, use the **Proxmox roles** tab to assign roles, or switch to **Individual permissions** to grant specific privileges. **Save** stages the principal’s changes. **Submit** applies the staged assignments to Proxmox.

Turning on an individual permission grants the privilege through a native role. Turning off an individual permission clears its direct grant. Group memberships, other assigned roles, and inherited permissions can still grant access. New assignments automatically propagate to descendants. Proxmox denies access when no applicable assignment grants the privilege.

## SDN

Open [VNets](/admin/sdn) to review and manage Proxmox VNets known to
Kamino. The page lists each VNet with edit and delete actions.

1. Review the current VNet table after opening the page.
2. Use **Create** to add a VNet, or edit an existing row to change its
   settings.
3. Choose **Apply SDN** when you are ready to push pending SDN changes to
   Proxmox. A confirmation dialog appears before apply runs.
4. Bulk **Delete** removes selected VNets and applies SDN afterward.

Deleting a VNet applies SDN immediately as part of the removal workflow.

Pod clone targets bind pod networking to specific VNets. Once a target is in
use, its network identity settings cannot be edited. To place future clones on
different VNets, create a new clone target and assign it while editing the
published pod; existing development pods and clones are not moved.

## Operation recovery

The published pods page lists interrupted operations with their VMIDs and observed tasks. Reconcile the listed resources before resolving the review. Kamino keeps retired request history in PostgreSQL. It checks previously recorded provider tasks until their outcomes are known.

## Audit logs

Open [Audit Logs](/admin/audit) to review direct virtual machine and pod
actions. The log is searchable and
paginated, and each entry shows time, actor, action, target, item or path,
status, and any error.
