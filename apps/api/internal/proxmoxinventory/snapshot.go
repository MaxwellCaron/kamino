package proxmoxinventory

import (
	"path"
	"sort"
	"strconv"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
)

func ResourceID(path string) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("kamino:proxmox:"+path))
}

// poolID returns the stable ID for a pool. A moved pool keeps its reference ID,
// so a pool later created at its old path skips IDs already claimed elsewhere.
func (s *Snapshot) poolID(pool string) uuid.UUID {
	aclPath := "/"
	if pool != "" {
		aclPath = "/pool/" + pool
	}
	id := ResourceID(aclPath)
	for n := 1; ; n++ {
		if owner, ok := s.claimed[id]; !ok || owner == pool {
			return id
		}
		id = ResourceID(aclPath + "#" + strconv.Itoa(n))
	}
}

func build(pools []proxmox.Pool, guests []proxmox.VM, permissions map[string]map[string]int, folders []database.ListPoolReferencesRow, refs []database.ListGuestReferencesRow) *Snapshot {
	out := &Snapshot{Items: make([]Item, 0, len(pools)+len(guests)+1), index: map[uuid.UUID]int{}, claimed: map[uuid.UUID]string{}}
	anchors := map[string]database.ListPoolReferencesRow{}
	for _, f := range folders {
		anchors[f.PoolPath] = f
		out.claimed[f.ID] = f.PoolPath
	}
	guestRefs := map[int]database.ListGuestReferencesRow{}
	for _, r := range refs {
		if _, ok := guestRefs[int(r.Vmid)]; !ok {
			guestRefs[int(r.Vmid)] = r
		}
	}
	add := func(item Item) { out.index[item.ID] = len(out.Items); out.Items = append(out.Items, item) }
	poolIDs := map[string]uuid.UUID{}
	addPool := func(id, name, comment string) {
		aclPath := "/"
		if id != "" {
			aclPath = "/pool/" + id
		}
		r := Row{
			ID:   out.poolID(id),
			Kind: database.InventoryItemKindFolder,
			Name: name,
		}
		if f, ok := anchors[id]; ok {
			r.ID = f.ID
			r.DirectVmLimit = f.VmLimit
		}
		if comment != "" {
			r.Description = &comment
		}
		if id != "" {
			parent := poolIDs[""]
			if p, ok := poolIDs[path.Dir(id)]; ok {
				parent = p
			}
			r.ParentID = &parent
			// Invisible ancestor pools can still carry a local quota.
			for ancestor := path.Dir(id); ; ancestor = path.Dir(ancestor) {
				if ancestor == "." || ancestor == "/" {
					r.EffectiveVmLimit = out.Items[0].EffectiveVmLimit
					break
				}
				if f := anchors[ancestor]; f.VmLimit != nil {
					r.EffectiveVmLimit = *f.VmLimit
					break
				}
			}
		}
		if r.DirectVmLimit != nil {
			r.EffectiveVmLimit = *r.DirectVmLimit
		}
		poolIDs[id] = r.ID
		add(Item{
			Row:              r,
			Path:             aclPath,
			PoolID:           id,
			GlobalVMAllocate: summaryPrivileges(permissions, "/vms")["VM.Allocate"] != 0,
			RootPoolAllocate: id == "" && summaryPrivileges(permissions, "/pool")["Pool.Allocate"] != 0,
			Privileges:       summaryPrivileges(permissions, aclPath),
		})
	}
	addPool("", "Proxmox", "")
	sort.Slice(pools, func(i, j int) bool { return pools[i].PoolID < pools[j].PoolID })
	for _, pool := range pools {
		if pool.PoolID != "" && path.Clean(pool.PoolID) == pool.PoolID && pool.PoolID[0] != '/' {
			addPool(pool.PoolID, path.Base(pool.PoolID), pool.Comment)
		}
	}
	sort.Slice(guests, func(i, j int) bool {
		if guests[i].Name != guests[j].Name {
			return guests[i].Name < guests[j].Name
		}
		return guests[i].VMID < guests[j].VMID
	})
	for _, v := range guests {
		p := poolIDs[""]
		if id, ok := poolIDs[v.Pool]; ok {
			p = id
		}
		out.Items[out.index[p]].VmCount++
		vmPath := "/vms/" + strconv.Itoa(v.VMID)
		id := ResourceID(vmPath)
		ref := guestRefs[v.VMID]
		if ref.InventoryItemID != uuid.Nil {
			id = ref.InventoryItemID
		}
		row := Row{
			ID:         id,
			Kind:       database.InventoryItemKindVm,
			ParentID:   &p,
			Name:       v.Name,
			Node:       &v.Node,
			Vmid:       new(int32(v.VMID)),
			GuestType:  &v.Type,
			IsTemplate: new(v.IsTemplate()),
			CpuCount:   new(int32(v.MaxCPU)),
			MemoryMb:   new(int32(v.MaxMem >> 20)),
			DiskGb:     new(float64(v.MaxDisk) / (1 << 30)),
		}
		if row.Name == "" {
			row.Name = strconv.Itoa(v.VMID)
		}
		add(Item{
			Row:             row,
			Path:            vmPath,
			PoolID:          v.Pool,
			Guest:           &v,
			UpstreamUUID:    ref.UpstreamUuid,
			PinnedGuestType: ref.GuestType,
			PinnedPool:      ref.PoolPath,
			Privileges:      summaryPrivileges(permissions, vmPath),
		})
	}
	return out
}

// Proxmox omits unassigned paths from the bulk response. The closest returned
// ancestor contributes only propagated privileges to these display hints.
func summaryPrivileges(perms map[string]map[string]int, p string) map[string]int {
	if v, ok := perms[p]; ok {
		return v
	}
	for p != "/" {
		p = path.Dir(p)
		if v, ok := perms[p]; ok {
			out := map[string]int{}
			for k, n := range v {
				if n != 0 {
					out[k] = n
				}
			}
			return out
		}
	}
	return nil
}
