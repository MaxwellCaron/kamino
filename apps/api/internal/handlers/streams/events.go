package streams

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/MaxwellCaron/kamino/internal/handlers/httpx"
	"github.com/MaxwellCaron/kamino/internal/inventory"
	"github.com/MaxwellCaron/kamino/internal/podprogress"
	"github.com/MaxwellCaron/kamino/internal/proxmox/vmstatus"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type eventsAuthz interface {
	IsManager(ctx context.Context, principalID uuid.UUID) (bool, error)
	FilterVisibleStatuses(ctx context.Context, principalID uuid.UUID, statuses map[int]string) (map[int]string, error)
}

type EventsHandler struct {
	PodProgress       publishProgressSource
	InventoryNotifier *inventory.Notifier
	VMNotifier        *vmstatus.Notifier
	Authz             eventsAuthz
	Sessions          httpx.LiveSessionValidator
}

func writeSSEvent(w http.ResponseWriter, eventType string, event any) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventType, payload)
	return err
}

// Stream pushes dashboard-wide server events over a single authenticated SSE
// connection.
func (h *EventsHandler) Stream(c *gin.Context) {
	principalID, ok := httpx.CurrentPrincipalID(c)
	if !ok {
		httpx.WriteUnauthorized(c)
		return
	}
	sessionID, ok := httpx.CurrentSessionID(c)
	if !ok {
		httpx.WriteUnauthorized(c)
		return
	}
	if h.Sessions == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "events unavailable"})
		return
	}

	if h.InventoryNotifier == nil && h.VMNotifier == nil && h.PodProgress == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "events unavailable"})
		return
	}

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "streaming unsupported"})
		return
	}

	var inventoryEvents <-chan inventory.Event
	if h.InventoryNotifier != nil {
		events, unsubscribe := h.InventoryNotifier.Subscribe()
		defer unsubscribe()
		inventoryEvents = events
	}

	var vmEvents <-chan vmstatus.Event
	var initialVMEvent *vmstatus.Event
	if h.VMNotifier != nil {
		events, unsubscribe := h.VMNotifier.Subscribe()
		defer unsubscribe()
		vmEvents = events

		if h.Authz == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "authorization unavailable"})
			return
		}

		initialStatuses, err := h.Authz.FilterVisibleStatuses(
			c.Request.Context(),
			principalID,
			h.VMNotifier.Current(),
		)
		if err != nil {
			httpx.WriteLoggedError(c, http.StatusInternalServerError, "failed to authorize VM statuses", "filter initial vm status event", err)
			return
		}

		initialVMEvent = &vmstatus.Event{
			Type:      "vm.statuses.changed",
			Statuses:  initialStatuses,
			Timestamp: time.Now().UTC(),
		}
	}

	var publishProgressEvents <-chan podprogress.Snapshot
	if h.Authz != nil && h.PodProgress != nil {
		events, unsubscribe := h.PodProgress.SubscribePublish()
		defer unsubscribe()
		publishProgressEvents = events
	}

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")

	fmt.Fprint(c.Writer, ": dashboard stream connected\n\n")
	if initialVMEvent != nil {
		if err := writeSSEvent(c.Writer, initialVMEvent.Type, initialVMEvent); err != nil {
			return
		}
	}
	flusher.Flush()

	heartbeat := time.NewTicker(httpx.LiveCheckInterval)
	defer heartbeat.Stop()

	h.streamLoop(c, principalID, sessionID, flusher, inventoryEvents, vmEvents, publishProgressEvents, heartbeat.C)
}

func (h *EventsHandler) streamLoop(
	c *gin.Context,
	principalID uuid.UUID,
	sessionID uuid.UUID,
	flusher http.Flusher,
	inventoryEvents <-chan inventory.Event,
	vmEvents <-chan vmstatus.Event,
	publishProgressEvents <-chan podprogress.Snapshot,
	heartbeatTick <-chan time.Time,
) {
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case event, ok := <-inventoryEvents:
			if !ok {
				inventoryEvents = nil
				continue
			}
			event.ItemID = nil
			if err := writeSSEvent(c.Writer, event.Type, event); err != nil {
				return
			}
			flusher.Flush()
		case event, ok := <-vmEvents:
			if !ok {
				vmEvents = nil
				continue
			}

			filteredStatuses, err := h.filterVMStatuses(c.Request.Context(), principalID, event.Statuses)
			if err != nil {
				return
			}

			payload := vmstatus.Event{
				Type:      event.Type,
				Statuses:  filteredStatuses,
				Timestamp: event.Timestamp,
			}
			if err := writeSSEvent(c.Writer, payload.Type, payload); err != nil {
				return
			}
			flusher.Flush()
		case event, ok := <-publishProgressEvents:
			if !ok {
				publishProgressEvents = nil
				continue
			}
			isManager, err := h.authorizePublishProgressEvent(c.Request.Context(), principalID)
			if err != nil {
				log.Printf("sse publish progress authorization failed: %v", err)
				return
			}
			if !isManager {
				continue
			}
			if err := writeSSEvent(c.Writer, podprogress.PublishEventType, event); err != nil {
				return
			}
			flusher.Flush()
		case <-heartbeatTick:
			if err := h.Sessions.ValidateLiveSession(c.Request.Context(), sessionID, principalID); err != nil {
				return
			}
			fmt.Fprint(c.Writer, ": heartbeat\n\n")
			flusher.Flush()
		}
	}
}

// filterVMStatuses recomputes visible VM statuses with a fresh principal cache each call.
func (h *EventsHandler) filterVMStatuses(
	ctx context.Context,
	principalID uuid.UUID,
	statuses map[int]string,
) (map[int]string, error) {
	return h.Authz.FilterVisibleStatuses(httpx.FreshAuthzContext(ctx), principalID, statuses)
}

// authorizePublishProgressEvent rechecks Manager status fresh for every progress event.
func (h *EventsHandler) authorizePublishProgressEvent(
	ctx context.Context,
	principalID uuid.UUID,
) (bool, error) {
	return h.Authz.IsManager(httpx.FreshAuthzContext(ctx), principalID)
}

type publishProgressSource interface {
	SubscribePublish() (<-chan podprogress.Snapshot, func())
}
