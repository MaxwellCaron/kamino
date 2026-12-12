package authorization

import (
	"testing"
)

// TestMaskHas characterizes the Mask.Has bit-check helper.
func TestMaskHas(t *testing.T) {
	cases := []struct {
		name     string
		mask     Mask
		required Mask
		want     bool
	}{
		{"exact match", View, View, true},
		{"superset", View | PowerVM | ConsoleVM, PowerVM, true},
		{"two bits both present", View | PowerVM, View | PowerVM, true},
		{"two bits one missing", View, View | PowerVM, false},
		{"zero mask nonzero required", 0, View, false},
		{"zero required always true", View, 0, true},
		{"both zero", 0, 0, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.mask.Has(tc.required); got != tc.want {
				t.Errorf("Mask(%b).Has(%b): got %v, want %v", tc.mask, tc.required, got, tc.want)
			}
		})
	}
}

// TestEffectivePermissionsHas characterizes EffectivePermissions.Has behavior.
func TestEffectivePermissionsHas(t *testing.T) {
	cases := []struct {
		name     string
		allowed  Mask
		required Mask
		want     bool
	}{
		{"exact bit match", View, View, true},
		{"superset allowed", View | PowerVM | ConsoleVM, PowerVM, true},
		{"two bits required both present", View | PowerVM, View | PowerVM, true},
		{"two bits required one missing", View, View | PowerVM, false},
		{"zero allowed nonzero required", 0, View, false},
		{"zero required always true", View, 0, true},
		{"zero allowed zero required", 0, 0, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := EffectivePermissions{AllowedMask: tc.allowed}
			if got := p.Has(tc.required); got != tc.want {
				t.Errorf("Has(%b) with AllowedMask=%b: got %v, want %v", tc.required, tc.allowed, got, tc.want)
			}
		})
	}
}

func TestEffectiveManagementPermissionsHas(t *testing.T) {
	cases := []struct {
		name     string
		grants   []ManagementPermission
		required ManagementPermission
		want     bool
	}{
		{"present grant", []ManagementPermission{ManagementPermissionManager}, ManagementPermissionManager, true},
		{"admin grant present", []ManagementPermission{ManagementPermissionAdministrator, ManagementPermissionManager}, ManagementPermissionAdministrator, true},
		{"absent grant", []ManagementPermission{ManagementPermissionManager}, ManagementPermissionAdministrator, false},
		{"empty grants", nil, ManagementPermissionManager, false},
		{"multiple grants present checked", []ManagementPermission{ManagementPermissionAdministrator, ManagementPermissionManager}, ManagementPermissionManager, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := EffectiveManagementPermissions{Grants: tc.grants}
			if got := p.Has(tc.required); got != tc.want {
				t.Errorf("Has(%q) with grants=%v: got %v, want %v", tc.required, tc.grants, got, tc.want)
			}
		})
	}
}

// TestKnownInventoryPermissionMask characterizes the full-access mask.
func TestKnownInventoryPermissionMask(t *testing.T) {
	mask := KnownInventoryPermissionMask()

	if mask == 0 {
		t.Error("KnownInventoryPermissionMask() returned 0, want nonzero")
	}

	if mask != FullAccessMask {
		t.Errorf("KnownInventoryPermissionMask() = %b, want FullAccessMask = %b", mask, FullAccessMask)
	}

	if (mask & View) != View {
		t.Errorf("KnownInventoryPermissionMask() does not include View bit; got %b", mask)
	}
}
