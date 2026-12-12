package proxmox

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestTaskCheckpointPrecedesPowerStatusPoll(t *testing.T) {
	for _, tc := range []struct {
		name              string
		checkpointError   bool
		statusUnavailable bool
		wantPolls         int32
	}{
		{"accepted and completed", false, false, 1},
		{"checkpoint unavailable", true, false, 0},
		{"task status unavailable", false, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const upid = "UPID:node1:test"
			var submissions, polls, checkpoints atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodPost && r.URL.Path == "/api2/json/nodes/node1/qemu/101/status/start":
					submissions.Add(1)
					writeAPIResponse(t, w, http.StatusOK, upid)
				case r.Method == http.MethodGet && r.URL.Path == "/api2/json/nodes/node1/tasks/"+upid+"/status":
					if checkpoints.Load() != 1 {
						t.Error("status poll preceded durable checkpoint")
					}
					polls.Add(1)
					if tc.statusUnavailable {
						w.WriteHeader(http.StatusBadGateway)
						return
					}
					writeAPIResponse(t, w, http.StatusOK, TaskStatus{Status: "stopped", ExitStatus: "OK"})
				default:
					t.Errorf("unexpected upstream operation %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusBadRequest)
				}
			}))
			defer server.Close()
			ctx := WithTaskObserver(WithServiceCredentials(t.Context()), func(_ context.Context, task Task) error {
				if task.Node != "node1" || task.UPID != upid || submissions.Load() != 1 {
					t.Errorf("unexpected accepted task %+v", task)
				}
				checkpoints.Add(1)
				if tc.checkpointError {
					return errors.New("checkpoint unavailable")
				}
				return nil
			})
			err := NewHTTPTestClient(server).StartVM(ctx, GuestQEMU, "node1", 101)
			wantUnconfirmed := tc.checkpointError || tc.statusUnavailable
			if (err != nil) != wantUnconfirmed || errors.Is(err, ErrOutcomeUnconfirmed) != wantUnconfirmed {
				t.Fatalf("power result = %v, want unconfirmed = %v", err, wantUnconfirmed)
			}
			if submissions.Load() != 1 || checkpoints.Load() != 1 || polls.Load() != tc.wantPolls {
				t.Fatalf("submits=%d checkpoints=%d polls=%d", submissions.Load(), checkpoints.Load(), polls.Load())
			}
		})
	}
}

func TestUncertainTaskSubmissionDoesNotCheckpointOrReplay(t *testing.T) {
	for _, tc := range []struct {
		name      string
		code      int
		body      string
		uncertain bool
	}{
		{"blank task identifier", 200, `{"data":""}`, true},
		{"missing task identifier", 200, `{}`, true},
		{"gateway timeout", 504, "", true},
		{"gateway failed", 502, "", true},
		{"service unavailable", 503, "", true},
		{"explicit rejection", 403, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var submits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					t.Errorf("unexpected request after uncertain submission: %s", r.Method)
				}
				submits.Add(1)
				w.WriteHeader(tc.code)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			ctx := WithTaskObserver(WithServiceCredentials(t.Context()), func(context.Context, Task) error { t.Error("checkpoint without a confirmed task ID"); return nil })
			err := NewHTTPTestClient(server).StartVM(ctx, GuestQEMU, "node1", 101)
			if err == nil || errors.Is(err, ErrOutcomeUnconfirmed) != tc.uncertain || submits.Load() != 1 {
				t.Fatalf("result=%v, submits=%d", err, submits.Load())
			}
		})
	}
}
