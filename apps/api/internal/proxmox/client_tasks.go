package proxmox

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

type Task struct {
	Node string
	UPID string
}

type TaskStatus struct {
	Status     string `json:"status"`     // "running" or "stopped"
	ExitStatus string `json:"exitstatus"` // OK, WARNINGS: <count>, or error
}

// WithTaskObserver checkpoints an accepted task before the first status poll.
func WithTaskObserver(ctx context.Context, observe func(context.Context, Task) error) context.Context {
	return context.WithValue(ctx, taskObserverKey{}, observe)
}

type taskObserverKey struct{}

var ErrOutcomeUnconfirmed = errors.New("Proxmox outcome unconfirmed")

func (s TaskStatus) Finished() (bool, error) {
	if s.Status != "stopped" || s.ExitStatus == "" {
		return false, nil
	}
	if s.ExitStatus != "OK" && !isTaskWarningStatus(s.ExitStatus) {
		return true, fmt.Errorf("proxmox task failed: %s", s.ExitStatus)
	}
	return true, nil
}

func isTaskWarningStatus(exitStatus string) bool {
	return strings.HasPrefix(exitStatus, "WARNINGS: ")
}

func (c *Client) GetTaskStatus(ctx context.Context, node, upid string) (*TaskStatus, error) {
	if err := c.requireAllowedNode(node); err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/api2/json/nodes/%s/tasks/%s/status", node, upid)
	var resp apiResponse[TaskStatus]
	if err := c.get(ctx, path, &resp); err != nil {
		return nil, fmt.Errorf("fetching task status: %w", err)
	}
	return &resp.Data, nil
}

// waitForTask polls until the task stops; nil means OK or WARNINGS: <count>.
func (c *Client) waitForTask(ctx context.Context, node, upid string) error {
	_, err := c.waitForTaskResult(ctx, node, upid)
	return err
}

func (c *Client) waitForTaskResult(ctx context.Context, node, upid string) (*TaskStatus, error) {
	if err := c.requireAllowedNode(node); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrOutcomeUnconfirmed, err)
	}
	if strings.TrimSpace(upid) == "" {
		return nil, fmt.Errorf("%w: no task identifier in response", ErrOutcomeUnconfirmed)
	}
	if observe, ok := ctx.Value(taskObserverKey{}).(func(context.Context, Task) error); ok {
		if err := observe(ctx, Task{Node: node, UPID: upid}); err != nil {
			return nil, fmt.Errorf("%w: checkpointing accepted task: %w", ErrOutcomeUnconfirmed, err)
		}
	}
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		status, err := c.GetTaskStatus(ctx, node, upid)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrOutcomeUnconfirmed, err)
		}
		if done, err := status.Finished(); done {
			return status, err
		}
		if status.Status != "running" {
			return nil, fmt.Errorf("%w: task %s has no final result", ErrOutcomeUnconfirmed, upid)
		}

		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("%w: %w", ErrOutcomeUnconfirmed, ctx.Err())
		case <-ticker.C:
		}
	}
}
