type Caption = readonly [label: string, description: string]

const sectionCaptions: Record<string, Caption> = {
  VM: ["Virtual machines", "Control guest access, configuration and recovery."],
  Sys: ["Hosts and cluster", "Inspect nodes and manage host services."],
  Datastore: [
    "Storage",
    "Manage storage definitions, volumes and installation media.",
  ],
  SDN: [
    "Software-defined networking",
    "Manage virtual networks and connect guests.",
  ],
  Pool: ["Resource pools", "Organize resources and control access to pools."],
  Mapping: ["Resource mappings", "Manage named mappings to cluster resources."],
  User: ["User accounts", "Manage user records in Proxmox."],
  Group: ["Groups", "Manage groups in the Proxmox directory."],
  Realm: [
    "Authentication realms",
    "Manage identity providers and realm users.",
  ],
  Permissions: ["Access control", "Delegate permissions on Proxmox resources."],
}

const vmGroups: Record<string, Caption> = {
  Config: ["Configuration", "Change guest hardware and startup settings."],
  GuestAgent: [
    "Guest agent",
    "Interact with the operating system through the guest agent.",
  ],
  Snapshot: ["Snapshots and backups", "Capture or restore guest state."],
  Operations: ["Guest operations", "Inspect, run and move guests."],
}

const actions: Record<string, Caption> = {
  "VM.Config.CPU": [
    "Configure processors",
    "Change the guest CPU model, cores and sockets.",
  ],
  "VM.Config.Memory": [
    "Configure memory",
    "Adjust RAM and memory ballooning settings.",
  ],
  "VM.Config.Disk": [
    "Configure disks",
    "Add, resize or change attached virtual disks.",
  ],
  "VM.Config.Network": [
    "Configure network adapters",
    "Change the guest’s virtual network interfaces.",
  ],
  "VM.Config.HWType": [
    "Configure hardware types",
    "Change emulated machine and device types.",
  ],
  "VM.Config.Options": [
    "Change guest options",
    "Edit general settings such as the guest name and boot order.",
  ],
  "VM.Config.CDROM": [
    "Change optical media",
    "Mount or eject media in the guest’s optical drive.",
  ],
  "VM.Config.Cloudinit": [
    "Configure cloud-init",
    "Edit the initialization settings passed to the guest.",
  ],
  "VM.Audit": [
    "View guest details",
    "Read the guest’s configuration and status.",
  ],
  "VM.Allocate": [
    "Create or remove guests",
    "Allocate new guests or delete existing ones.",
  ],
  "VM.Clone": ["Clone guests", "Use this guest as the source for a clone."],
  "VM.Console": [
    "Open the console",
    "Connect to the guest’s interactive console.",
  ],
  "VM.Migrate": ["Migrate guests", "Move guests between cluster nodes."],
  "VM.Replicate": [
    "Manage replication",
    "Configure guest storage replication jobs.",
  ],
  "VM.PowerMgmt": ["Control power", "Start, stop, suspend or restart guests."],
  "VM.Backup": ["Back up guests", "Create guest backups."],
  "VM.Snapshot": ["Manage snapshots", "Create or delete guest snapshots."],
  "VM.Snapshot.Rollback": [
    "Restore a snapshot",
    "Roll the guest back to a saved snapshot.",
  ],
  "VM.GuestAgent.Audit": [
    "Read guest information",
    "Query the guest operating system through its agent.",
  ],
  "VM.GuestAgent.FileRead": [
    "Read guest files",
    "Read files inside the guest through its agent.",
  ],
  "VM.GuestAgent.FileWrite": [
    "Write guest files",
    "Write files inside the guest through its agent.",
  ],
  "VM.GuestAgent.FileSystemMgmt": [
    "Manage guest filesystems",
    "Run filesystem operations such as freeze and thaw.",
  ],
  "VM.GuestAgent.Unrestricted": [
    "Run unrestricted agent commands",
    "Issue any supported guest-agent command, including executing programs.",
  ],
  "Sys.Audit": [
    "View host information",
    "Inspect node status and system configuration.",
  ],
  "Sys.Console": ["Open the host console", "Connect to a node’s console."],
  "Sys.Modify": [
    "Change system settings",
    "Modify system configuration at the assigned path.",
  ],
  "Sys.Syslog": ["Read system logs", "Inspect node logs for diagnostics."],
  "Sys.PowerMgmt": ["Control host power", "Shut down or reboot a node."],
  "Sys.Incoming": [
    "Accept incoming migrations",
    "Receive guest migrations from another cluster.",
  ],
  "Sys.AccessNetwork": [
    "Access external networks",
    "Allow supported host operations to fetch remote content.",
  ],
  "Datastore.Audit": [
    "View storage",
    "Inspect storage usage and available content.",
  ],
  "Datastore.Allocate": [
    "Manage storage",
    "Create, modify or remove storage definitions and content.",
  ],
  "Datastore.AllocateSpace": [
    "Allocate disk space",
    "Allocate space for guest disks on this storage.",
  ],
  "Datastore.AllocateTemplate": [
    "Manage images and templates",
    "Store ISO images and container templates.",
  ],
  "SDN.Allocate": [
    "Manage virtual networks",
    "Create or change software-defined network resources.",
  ],
  "SDN.Audit": [
    "View virtual networks",
    "Inspect software-defined network settings.",
  ],
  "SDN.Use": [
    "Use virtual networks",
    "Attach guest interfaces to a virtual network.",
  ],
  "Pool.Allocate": [
    "Manage pools",
    "Create or remove pools and manage their membership.",
  ],
  "Pool.Audit": ["View pools", "Inspect pool details and membership."],
  "Mapping.Audit": ["View mappings", "Inspect resource mapping definitions."],
  "Mapping.Modify": [
    "Manage mappings",
    "Create or update cluster resource mappings.",
  ],
  "Mapping.Use": [
    "Use mapped resources",
    "Assign a mapped resource to a guest.",
  ],
  "Permissions.Modify": [
    "Manage permissions",
    "Change role assignments on this path.",
  ],
  "User.Modify": ["Manage users", "Modify Proxmox user accounts."],
  "Group.Allocate": ["Manage groups", "Create, edit or remove Proxmox groups."],
  "Realm.Allocate": [
    "Manage realms",
    "Add or configure authentication realms.",
  ],
  "Realm.AllocateUser": [
    "Manage realm users",
    "Add or remove user entries in a realm.",
  ],
}

function readable(value: string) {
  return value.replaceAll(".", " ").replace(/([a-z])([A-Z])/g, "$1 $2")
}

export function privilegeInfo(id: string) {
  const [scope, category] = id.split(".")
  const [section, sectionDescription] = sectionCaptions[scope] ?? [
    readable(scope),
    "Additional privileges reported by Proxmox.",
  ]
  const group =
    scope === "VM"
      ? (vmGroups[category === "Backup" ? "Snapshot" : category] ??
        vmGroups.Operations)
      : undefined
  const [label, description] = actions[id] ?? [
    readable(id.slice(scope.length + 1) || id),
    "Privilege defined by this Proxmox cluster.",
  ]
  return {
    section,
    sectionDescription,
    subsection: group?.[0] ?? "",
    subsectionDescription: group?.[1] ?? "",
    label,
    description,
  }
}

const predefinedRoles: Record<string, string> = {
  Administrator:
    "Grants all Proxmox privileges at the assigned path, including permission delegation.",
  PVEAdmin:
    "Administers guests, storage, pools and networking with a broad set of operational privileges.",
  PVEAuditor:
    "Provides read-only access to inspect resources and their configuration.",
  PVEVMAdmin:
    "Manages the guest lifecycle, including hardware changes, cloning, migration and snapshots.",
  PVEVMUser:
    "Operates existing guests, including power, console access, backups and changing optical media.",
  PVETemplateUser: "Views and clones guest templates.",
  PVEDatastoreAdmin:
    "Administers storage definitions, disk space, images and templates.",
  PVEDatastoreUser: "Views storage and allocates disk space.",
  PVEPoolAdmin: "Creates and manages resource pools and their membership.",
  PVEPoolUser: "Views pool details and membership.",
  PVESDNAdmin:
    "Configures, inspects and uses software-defined network resources.",
  PVESDNUser: "Views and uses software-defined network resources.",
  PVESysAdmin:
    "Inspects host configuration and logs and connects to the host console.",
  PVEUserAdmin: "Manages user accounts and groups within the assigned scope.",
  PVEMappingAdmin: "Defines, inspects and uses cluster resource mappings.",
  PVEMappingUser: "Inspects and uses existing resource mappings.",
}

export function roleDescription(role: { roleid: string; privs: string }) {
  if (Object.hasOwn(predefinedRoles, role.roleid))
    return predefinedRoles[role.roleid]
  const privileges = role.privs
    .split(",")
    .map((id) => id.trim())
    .filter(Boolean)
  if (!privileges.length) return "Grants no privileges."
  const examples = privileges
    .slice()
    .sort()
    .slice(0, 3)
    .map((id) => privilegeInfo(id).label.toLowerCase())
  const extra = privileges.length - examples.length
  return `Can ${examples.join(", ")}${extra ? `, plus ${extra} more ${extra === 1 ? "privilege" : "privileges"}` : ""}.`
}

export function searchPrivilegeSections(
  privileges: Iterable<string>,
  search: string
) {
  const term = search.trim().toLowerCase()
  const matches = [...new Set(privileges)]
    .sort()
    .map((id) => ({ id, ...privilegeInfo(id) }))
    .filter((row) =>
      [row.id, row.label, row.description, row.section, row.subsection].some(
        (field) => field.toLowerCase().includes(term)
      )
    )
  type Subsection = { label: string; description: string; rows: typeof matches }
  const sections: Array<{
    label: string
    description: string
    subsections: Array<Subsection>
  }> = []
  for (const row of matches) {
    let section = sections.find((group) => group.label === row.section)
    if (!section) {
      section = {
        label: row.section,
        description: row.sectionDescription,
        subsections: [],
      }
      sections.push(section)
    }
    let subsection = section.subsections.find(
      (group) => group.label === row.subsection
    )
    if (!subsection) {
      subsection = {
        label: row.subsection,
        description: row.subsectionDescription,
        rows: [],
      }
      section.subsections.push(subsection)
    }
    subsection.rows.push(row)
  }
  return { sections, count: matches.length }
}
