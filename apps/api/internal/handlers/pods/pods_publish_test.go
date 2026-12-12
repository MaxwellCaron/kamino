package pods

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/inventory"
	"github.com/MaxwellCaron/kamino/internal/inventoryops"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestNormalizePublishPodTasks(t *testing.T) {
	t.Run("allows nil tasks", func(t *testing.T) {
		tasks, reqErr := normalizePublishPodTasks(nil)
		if reqErr != nil {
			t.Fatalf("unexpected error: %v", reqErr)
		}
		if len(tasks) != 0 {
			t.Fatalf("tasks = %v, want empty", tasks)
		}
	})

	t.Run("allows an empty task list", func(t *testing.T) {
		tasks, reqErr := normalizePublishPodTasks([]publishPodTaskRequest{})
		if reqErr != nil {
			t.Fatalf("unexpected error: %v", reqErr)
		}
		if len(tasks) != 0 {
			t.Fatalf("tasks = %v, want empty", tasks)
		}
	})

	t.Run("still validates configured tasks", func(t *testing.T) {
		_, reqErr := normalizePublishPodTasks([]publishPodTaskRequest{{
			Title:   " ",
			Content: "Instructions",
		}})
		if reqErr == nil {
			t.Fatal("expected validation error")
		}
		if reqErr.UserMessage != "task title must be between 1 and 64 characters" {
			t.Fatalf("message = %q", reqErr.UserMessage)
		}
	})

	t.Run("retains the task limit", func(t *testing.T) {
		_, reqErr := normalizePublishPodTasks(make([]publishPodTaskRequest, 21))
		if reqErr == nil {
			t.Fatal("expected validation error")
		}
		if reqErr.UserMessage != "you can add up to 20 tasks" {
			t.Fatalf("message = %q", reqErr.UserMessage)
		}
	})
}

func TestPublishedPodDeleteDecision(t *testing.T) {
	tests := []struct {
		name        string
		cloneCount  int32
		err         error
		wantStatus  int
		wantMessage string
		wantDecided bool
	}{
		{
			name:        "not found",
			err:         pgx.ErrNoRows,
			wantStatus:  http.StatusNotFound,
			wantMessage: "pod not found",
			wantDecided: true,
		},
		{
			name:        "zero clones proceed",
			cloneCount:  0,
			wantDecided: true,
		},
		{
			name:        "positive clones blocked",
			cloneCount:  2,
			wantStatus:  http.StatusConflict,
			wantMessage: publishedPodDeleteBlockedMessage,
			wantDecided: true,
		},
		{
			name:        "unrelated database error",
			err:         errors.New("connection reset"),
			wantDecided: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, message, decided := publishedPodDeleteDecision(tt.cloneCount, tt.err)
			if decided != tt.wantDecided {
				t.Fatalf("decided = %v, want %v", decided, tt.wantDecided)
			}
			if status != tt.wantStatus {
				t.Fatalf("status = %d, want %d", status, tt.wantStatus)
			}
			if message != tt.wantMessage {
				t.Fatalf("message = %q, want %q", message, tt.wantMessage)
			}
		})
	}
}

func TestPublishedPodDeleteHasCloneConflict(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{
			name: "restrict violation",
			err:  &pgconn.PgError{Code: "23001"},
			want: true,
		},
		{
			name: "foreign key violation",
			err:  &pgconn.PgError{Code: "23503"},
			want: true,
		},
		{
			name: "unique violation",
			err:  &pgconn.PgError{Code: "23505"},
			want: false,
		},
		{
			name: "unrelated error",
			err:  errors.New("boom"),
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := publishedPodDeleteHasCloneConflict(tt.err); got != tt.want {
				t.Fatalf("publishedPodDeleteHasCloneConflict() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParsePublishedPodStatus(t *testing.T) {
	tests := []struct {
		input   string
		want    database.PublishedPodStatus
		wantErr bool
	}{
		{"listed", database.PublishedPodStatusListed, false},
		{"unlisted", database.PublishedPodStatusUnlisted, false},
		{" listed ", database.PublishedPodStatusListed, false},
		{" unlisted ", database.PublishedPodStatusUnlisted, false},
		{"draft", "", true},
		{"", "", true},
		{"LISTED", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := parsePublishedPodStatus(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error for input %q, got %v", tt.input, got)
				}
			} else {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if got != tt.want {
					t.Errorf("got %q, want %q", got, tt.want)
				}
			}
		})
	}
}

func TestPublishedPodQuestionAnswerStateChanged(t *testing.T) {
	existing := database.ListPublishedPodQuestionsByTaskIDsRow{
		Title:         "What is 2+2?",
		AnswerOutline: "4",
	}

	t.Run("no change returns false", func(t *testing.T) {
		next := normalizedPublishPodQuestion{Title: "What is 2+2?", AnswerOutline: "4"}
		if publishedPodQuestionAnswerStateChanged(existing, next) {
			t.Error("expected false for unchanged question")
		}
	})
	t.Run("title change returns true", func(t *testing.T) {
		next := normalizedPublishPodQuestion{Title: "What is 3+3?", AnswerOutline: "4"}
		if !publishedPodQuestionAnswerStateChanged(existing, next) {
			t.Error("expected true for title change")
		}
	})
	t.Run("answer change returns true", func(t *testing.T) {
		next := normalizedPublishPodQuestion{Title: "What is 2+2?", AnswerOutline: "five"}
		if !publishedPodQuestionAnswerStateChanged(existing, next) {
			t.Error("expected true for answer change")
		}
	})
	t.Run("case-insensitive answer match returns false", func(t *testing.T) {
		next := normalizedPublishPodQuestion{Title: "What is 2+2?", AnswerOutline: "4"}
		if publishedPodQuestionAnswerStateChanged(existing, next) {
			t.Error("expected false for case-insensitive match")
		}
	})
}

func TestInvalidPublishPod(t *testing.T) {
	err := invalidPublishPod("test message")
	if err == nil {
		t.Fatal("expected non-nil error")
	}
	if err.Status != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want %d", err.Status, http.StatusUnprocessableEntity)
	}
	if err.UserMessage != "test message" {
		t.Errorf("UserMessage = %q, want %q", err.UserMessage, "test message")
	}
}

func TestResolvePublishCloneTargetKey(t *testing.T) {
	tests := []struct {
		name      string
		requested string
		source    string
		want      string
	}{
		{name: "inherits source target", source: "development", want: "development"},
		{name: "inherits source target for blank request", requested: "  ", source: "development", want: "development"},
		{name: "keeps explicit published target", requested: " future ", source: "development", want: "future"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolvePublishCloneTargetKey(tt.requested, tt.source); got != tt.want {
				t.Fatalf("resolvePublishCloneTargetKey() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestValidPublishedPodImageURL(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  bool
	}{
		{name: "HTTPS URL", value: "https://images.example.com/pod.png", want: true},
		{name: "uppercase HTTPS URL", value: "HTTPS://images.example.com/pod.png", want: true},
		{name: "root-relative path", value: "/assets/pods/pod.png", want: true},
		{name: "HTTP URL", value: "http://images.example.com/pod.png", want: false},
		{name: "script URL", value: "javascript:alert(1)", want: false},
		{name: "protocol-relative URL", value: "//images.example.com/pod.png", want: false},
		{name: "relative path", value: "assets/pods/pod.png", want: false},
		{name: "URL with credentials", value: "https://user:password@images.example.com/pod.png", want: false},
		{name: "empty value", value: "", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := validPublishedPodImageURL(tt.value); got != tt.want {
				t.Fatalf("validPublishedPodImageURL(%q) = %v, want %v", tt.value, got, tt.want)
			}
		})
	}
}

func TestPublishedPodTemplateIDs(t *testing.T) {
	id1 := uuid.New()
	id2 := uuid.New()

	t.Run("extracts non-nil IDs", func(t *testing.T) {
		vms := []normalizedPublishPodVM{
			{SourceInventoryItemID: id1},
			{SourceInventoryItemID: id2},
		}
		got := publishedPodTemplateIDs(vms)
		if len(got) != 2 {
			t.Fatalf("len = %d, want 2", len(got))
		}
	})
	t.Run("skips nil UUIDs", func(t *testing.T) {
		vms := []normalizedPublishPodVM{
			{SourceInventoryItemID: id1},
			{SourceInventoryItemID: uuid.Nil},
			{SourceInventoryItemID: id2},
		}
		got := publishedPodTemplateIDs(vms)
		if len(got) != 2 {
			t.Fatalf("len = %d, want 2", len(got))
		}
	})
	t.Run("empty input", func(t *testing.T) {
		got := publishedPodTemplateIDs(nil)
		if len(got) != 0 {
			t.Fatalf("len = %d, want 0", len(got))
		}
	})
}

func TestNewPublishedPodTemplateIDs(t *testing.T) {
	id1 := uuid.New()
	id2 := uuid.New()
	id3 := uuid.New()

	existing := []database.ListPublishedPodVMsByPodIDsRow{
		{SourceInventoryItemID: id1},
	}

	t.Run("excludes existing", func(t *testing.T) {
		vms := []normalizedPublishPodVM{
			{SourceInventoryItemID: id1},
			{SourceInventoryItemID: id2},
			{SourceInventoryItemID: id3},
		}
		got := newPublishedPodTemplateIDs(vms, existing)
		if len(got) != 2 {
			t.Fatalf("len = %d, want 2", len(got))
		}
	})
	t.Run("skips nil UUIDs", func(t *testing.T) {
		vms := []normalizedPublishPodVM{
			{SourceInventoryItemID: uuid.Nil},
			{SourceInventoryItemID: id2},
		}
		got := newPublishedPodTemplateIDs(vms, existing)
		if len(got) != 1 {
			t.Fatalf("len = %d, want 1", len(got))
		}
	})
}

func int32Ptr(v int32) *int32 {
	return &v
}

func TestPublishedPodHostOctets(t *testing.T) {
	lan := "lan"
	dmz := "dmz"

	tests := []struct {
		name    string
		vms     []normalizedPublishPodVM
		wantErr bool
	}{
		{
			name: "nil allowed",
			vms: []normalizedPublishPodVM{
				{SegmentKey: &lan},
			},
		},
		{
			name: "boundary 2 allowed",
			vms: []normalizedPublishPodVM{
				{SegmentKey: &lan, HostOctet: int32Ptr(2)},
			},
		},
		{
			name: "boundary 254 allowed",
			vms: []normalizedPublishPodVM{
				{SegmentKey: &lan, HostOctet: int32Ptr(254)},
			},
		},
		{
			name: "value 1 rejected",
			vms: []normalizedPublishPodVM{
				{SegmentKey: &lan, HostOctet: int32Ptr(1)},
			},
			wantErr: true,
		},
		{
			name: "value 255 rejected",
			vms: []normalizedPublishPodVM{
				{SegmentKey: &lan, HostOctet: int32Ptr(255)},
			},
			wantErr: true,
		},
		{
			name: "router rejected",
			vms: []normalizedPublishPodVM{
				{IsRouter: true, HostOctet: int32Ptr(50)},
			},
			wantErr: true,
		},
		{
			name: "duplicate within one segment rejected",
			vms: []normalizedPublishPodVM{
				{SegmentKey: &lan, HostOctet: int32Ptr(50)},
				{SegmentKey: &lan, HostOctet: int32Ptr(50)},
			},
			wantErr: true,
		},
		{
			name: "same value across LAN and DMZ allowed",
			vms: []normalizedPublishPodVM{
				{SegmentKey: &lan, HostOctet: int32Ptr(50)},
				{SegmentKey: &dmz, HostOctet: int32Ptr(50)},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reqErr := validatePublishedPodHostOctets(tt.vms)
			if tt.wantErr && reqErr == nil {
				t.Fatal("expected error, got nil")
			}
			if !tt.wantErr && reqErr != nil {
				t.Fatalf("unexpected error: %v", reqErr.UserMessage)
			}
			if reqErr != nil && reqErr.Status != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want %d", reqErr.Status, http.StatusUnprocessableEntity)
			}
		})
	}
}

func TestPreservePublishedPodTemplateRefs(t *testing.T) {
	sourceID := uuid.New()
	existingID := uuid.New()
	lan := "lan"

	existingVMs := []database.ListPublishedPodVMsByPodIDsRow{
		{
			ID:                    existingID,
			SourceInventoryItemID: sourceID,
			Name:                  "web-1",
			CpuCount:              2,
			MemoryMb:              2048,
			DiskGb:                20,
		},
	}
	requestVMs := []normalizedPublishPodVM{
		{
			RequestInventoryItemID: sourceID,
			Name:                   "web-1",
			RoleID:                 "PVEVMUser",
			IsRouter:               false,
			SegmentKey:             &lan,
			HostOctet:              int32Ptr(50),
		},
	}

	preserved, reqErr := preservePublishedPodTemplateRefs(requestVMs, existingVMs)
	if reqErr != nil {
		t.Fatalf("unexpected error: %v", reqErr.UserMessage)
	}
	if len(preserved) != 1 {
		t.Fatalf("len = %d, want 1", len(preserved))
	}
	got := preserved[0]
	if got.RoleID != "PVEVMUser" {
		t.Errorf("preserved role = %q", got.RoleID)
	}
	if got.IsRouter != false {
		t.Errorf("IsRouter = %v, want false", got.IsRouter)
	}
	if got.SegmentKey == nil || *got.SegmentKey != lan {
		t.Errorf("SegmentKey = %v, want %q", got.SegmentKey, lan)
	}
	if got.HostOctet == nil || *got.HostOctet != 50 {
		t.Errorf("HostOctet = %v, want 50", got.HostOctet)
	}
}

func TestMarkSelectedUpdateVM(t *testing.T) {
	id1 := uuid.New()
	id2 := uuid.New()
	id3 := uuid.New()
	selected := map[uuid.UUID]struct{}{id1: {}, id2: {}}

	t.Run("marks matching IDs", func(t *testing.T) {
		matched := make(map[uuid.UUID]struct{})
		got := markSelectedUpdateVM(selected, matched, id1, id3)
		if !got {
			t.Error("expected true")
		}
		if _, ok := matched[id1]; !ok {
			t.Error("expected id1 in matched")
		}
		if _, ok := matched[id3]; ok {
			t.Error("id3 should not be in matched")
		}
	})
	t.Run("returns false when no match", func(t *testing.T) {
		matched := make(map[uuid.UUID]struct{})
		got := markSelectedUpdateVM(selected, matched, id3)
		if got {
			t.Error("expected false")
		}
	})
}

func TestDeletePublishedPodMetadataOrdersCatalogBeforeSourceFolder(t *testing.T) {
	var events []string

	err := deletePublishedPodMetadata(
		context.Background(),
		func(ctx context.Context) (int64, error) {
			events = append(events, "catalog")
			return 1, nil
		},
		func(ctx context.Context) error {
			events = append(events, "source_folder")
			return nil
		},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(events) != 2 || events[0] != "catalog" || events[1] != "source_folder" {
		t.Fatalf("events = %v, want [catalog source_folder]", events)
	}
}

func TestDeletePublishedPodMetadataZeroRowsIsNotFound(t *testing.T) {
	var sourceFolderCalled bool

	err := deletePublishedPodMetadata(
		context.Background(),
		func(ctx context.Context) (int64, error) { return 0, nil },
		func(ctx context.Context) error {
			sourceFolderCalled = true
			return nil
		},
	)
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("err = %v, want pgx.ErrNoRows", err)
	}
	if sourceFolderCalled {
		t.Fatal("expected source folder delete to be skipped when the catalog row is already gone")
	}
}

func TestDeletePublishedPodMetadataCatalogFailureSkipsSourceFolder(t *testing.T) {
	var sourceFolderCalled bool

	err := deletePublishedPodMetadata(
		context.Background(),
		func(ctx context.Context) (int64, error) { return 0, errors.New("db unavailable") },
		func(ctx context.Context) error {
			sourceFolderCalled = true
			return nil
		},
	)
	if err == nil {
		t.Fatal("expected error")
	}
	if sourceFolderCalled {
		t.Fatal("expected source folder delete to be skipped after catalog delete failure")
	}
}

func TestPublishedPodDeleteResourceFailurePreventsCatalogAndFolderCallbacks(t *testing.T) {
	var catalogCalled, sourceFolderCalled, poolsCalled atomic.Bool

	plan := inventory.FolderDeletionPlan{
		ProxmoxVMs:   []inventory.FolderDeletionVM{{Node: "pve1", VMID: 100, GuestType: "qemu"}},
		ProxmoxPools: []string{"Pods/Lab"},
	}

	var metadataErr error
	cbs := inventoryops.FolderResourceDeletionCallbacks{
		DeleteVM: func(ctx context.Context, vm inventory.FolderDeletionVM) error {
			return errors.New("proxmox unreachable")
		},
		DeletePools: func(ctx context.Context, poolIDs []string) error {
			poolsCalled.Store(true)
			return nil
		},
		DeleteMetadata: func(ctx context.Context) error {
			err := deletePublishedPodMetadata(
				ctx,
				func(ctx context.Context) (int64, error) {
					catalogCalled.Store(true)
					return 1, nil
				},
				func(ctx context.Context) error {
					sourceFolderCalled.Store(true)
					return nil
				},
			)
			metadataErr = err
			return err
		},
	}

	if err := inventoryops.RunFolderResourceDeletion(context.Background(), plan, 4, cbs); err == nil {
		t.Fatal("expected resource deletion error")
	}
	if poolsCalled.Load() {
		t.Fatal("expected pool deletion to be skipped after VM failure")
	}
	if catalogCalled.Load() || sourceFolderCalled.Load() {
		t.Fatal("expected catalog and source folder deletes to be skipped after resource failure")
	}
	if metadataErr != nil {
		t.Fatalf("metadataErr = %v, want nil (metadata callback never ran)", metadataErr)
	}
}

func TestPublishedPodDeleteSuccessOrdersResourceCleanupBeforeMetadataDeletes(t *testing.T) {
	var events []string

	plan := inventory.FolderDeletionPlan{
		ProxmoxVMs:   []inventory.FolderDeletionVM{{Node: "pve1", VMID: 100, GuestType: "qemu"}},
		ProxmoxPools: []string{"Pods/Lab/a0-Virtual-Machines", "Pods/Lab"},
	}

	cbs := inventoryops.FolderResourceDeletionCallbacks{
		DeleteVM: func(ctx context.Context, vm inventory.FolderDeletionVM) error {
			events = append(events, "vm")
			return nil
		},
		DeletePools: func(ctx context.Context, poolIDs []string) error {
			events = append(events, "pools")
			return nil
		},
		DeleteMetadata: func(ctx context.Context) error {
			return deletePublishedPodMetadata(
				ctx,
				func(ctx context.Context) (int64, error) {
					events = append(events, "catalog")
					return 1, nil
				},
				func(ctx context.Context) error {
					events = append(events, "source_folder")
					return nil
				},
			)
		},
	}

	if err := inventoryops.RunFolderResourceDeletion(context.Background(), plan, 4, cbs); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := []string{"vm", "pools", "catalog", "source_folder"}
	if len(events) != len(want) {
		t.Fatalf("events = %v, want %v", events, want)
	}
	for i := range want {
		if events[i] != want[i] {
			t.Fatalf("events = %v, want %v", events, want)
		}
	}
}

func TestPublishedCloneRolesUseCallerTicket(t *testing.T) {
	var reads, writes atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "PVEAuthCookie=test-ticket" || r.Header.Get("Authorization") != "" {
			t.Error("role operation did not use caller ticket")
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api2/json/access/roles":
			reads.Add(1)
			fmt.Fprint(w, `{"data":[{"roleid":"LabStudent"}]}`)
		case r.Method == http.MethodPut && r.URL.Path == "/api2/json/access/acl":
			writes.Add(1)
			if r.FormValue("path") != "/vms/123" || (r.FormValue("users") != "owner@ad" && r.FormValue("groups") != "lab-group") || r.FormValue("roles") != "LabStudent" || r.FormValue("propagate") != "0" || r.Header.Get("CSRFPreventionToken") != "test-csrf" {
				t.Error("unexpected clone role assignment")
			}
			fmt.Fprint(w, `{"data":null}`)
		default:
			t.Errorf("unexpected provider call %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	h := PodsHandler{PX: proxmox.NewHTTPTestClient(upstream)}
	ctx := proxmox.WithUserTicket(context.Background(), "session", proxmox.TicketAuthResult{Ticket: "test-ticket", CSRF: "test-csrf", IssuedAt: time.Now()})
	if err := h.validatePublishedRoles(ctx, []string{"", ""}); err != nil {
		t.Fatal(err)
	}
	if err := h.applyPublishedPodVMRole(ctx, "user", "owner@ad", 122, ""); err != nil {
		t.Fatal(err)
	}
	if reads.Load() != 0 || writes.Load() != 0 {
		t.Fatal("inherited access touched Proxmox ACLs")
	}
	if err := h.validatePublishedRoles(ctx, []string{"LabStudent", "LabStudent", ""}); err != nil {
		t.Fatal(err)
	}
	if err := h.validatePublishedRoles(ctx, []string{"RemovedRole"}); err == nil || err.Status != http.StatusUnprocessableEntity {
		t.Fatalf("missing role validation = %+v", err)
	}
	if err := h.applyPublishedPodVMRole(ctx, "user", "owner@ad", 123, "LabStudent"); err != nil {
		t.Fatal(err)
	}
	if err := h.applyPublishedPodVMRole(ctx, "group", "lab-group", 123, "LabStudent"); err != nil {
		t.Fatal(err)
	}
	if reads.Load() != 2 || writes.Load() != 2 {
		t.Fatalf("provider received %d role reads and %d assignments", reads.Load(), writes.Load())
	}
}
