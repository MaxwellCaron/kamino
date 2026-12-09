package proxmox

import (
	"testing"

	"github.com/google/uuid"
)

func TestInventorySummaryDoesNotRequireEditableDisk(t *testing.T) {
	for _, tc := range []struct {
		name string
		disk string
		want *float64
	}{
		{"diskless", "", new(float64(0))},
		{"normal", "local:vm-334-disk-0,size=8G", new(float64(8))},
		{"size unavailable", "local:vm-334-disk-0", nil},
		{"passthrough", "/dev/disk/by-id/example", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := map[string]any{"smbios1": "uuid=" + uuid.NewString()}
			if tc.disk != "" {
				data["scsi0"] = tc.disk
			}
			got, err := parseVMConfigSummary(data, 334)
			if err != nil {
				t.Fatal(err)
			}
			if got.Name != "VM 334" {
				t.Fatalf("unexpected name: %s", got.Name)
			}
			if (got.DiskGB == nil) != (tc.want == nil) || (tc.want != nil && *got.DiskGB != *tc.want) {
				t.Fatalf("unexpected disk size: %v", got.DiskGB)
			}
			if tc.name == "diskless" {
				if _, err := parseVMHardwareConfig(data); err == nil {
					t.Fatal("hardware editor should still reject missing editable disk")
				}
			}
		})
	}
}

func TestMissingGuestConfigMatchesExactProviderResponse(t *testing.T) {
	for _, tc := range []struct {
		status   int
		body     string
		expected bool
	}{
		{404, "not found", true},
		{500, `{"data":null,"message":"Configuration file 'nodes/pve1/qemu-server/113.conf' does not exist\n"}`, true},
		{500, "Configuration file 'nodes/pve2/qemu-server/113.conf' does not exist", false},
		{500, "Configuration file 'nodes/pve1/qemu-server/112.conf' does not exist", false},
		{500, "Configuration file 'nodes/pve1/lxc/113.conf' does not exist", false},
		{500, "storage or node not found", false},
		{403, "Configuration file 'nodes/pve1/qemu-server/113.conf' does not exist", false},
	} {
		err := unexpectedStatusErrorWithBody(tc.status, "/config", tc.body)
		if got := IsMissingGuestConfig(err, GuestQEMU, "pve1", 113); got != tc.expected {
			t.Errorf("status %d body %q: got %v", tc.status, tc.body, got)
		}
	}
}
