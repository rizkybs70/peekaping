package monitor

import (
	"context"
	"peekaping/internal/modules/events"
	"peekaping/internal/modules/heartbeat"

	"go.uber.org/dig"
	"go.uber.org/zap"
)

// MonitorEventListener handles monitor status change events
type MonitorEventListener struct {
	monitorService Service
	logger         *zap.SugaredLogger
}

type MonitorEventListenerParams struct {
	dig.In
	MonitorService Service
	Logger         *zap.SugaredLogger
}

func NewMonitorEventListener(p MonitorEventListenerParams) *MonitorEventListener {
	return &MonitorEventListener{
		monitorService: p.MonitorService,
		logger:         p.Logger.Named("[monitor-event-listener]"),
	}
}

// Subscribe subscribes to MonitorStatusChanged events
func (l *MonitorEventListener) Subscribe(eventBus events.EventBus) {
	events.Subscribe(events.NewSubscriber(eventBus, "monitor-status"), events.MonitorStatusChanged, l.handleMonitorStatusChanged)
}

func (l *MonitorEventListener) handleMonitorStatusChanged(ctx context.Context, hb heartbeat.Model) {
	monitorID := hb.MonitorID
	newStatus := hb.Status

	l.logger.Infof("Monitor status changed event received for monitor: %s, new status: %d", monitorID, newStatus)

	// A heartbeat names its monitor and nothing else, and the monitor's status is stored whatever its
	// workspace
	// Get the current monitor to check if status actually changed
	currentMonitor, err := l.monitorService.FindByIDAnyWorkspace(ctx, monitorID)
	if err != nil {
		l.logger.Errorf("Failed to get monitor %s: %v", monitorID, err)
		return
	}

	if currentMonitor == nil {
		l.logger.Warnf("Monitor %s not found", monitorID)
		return
	}

	// Only update if status actually changed
	if currentMonitor.Status == newStatus {
		l.logger.Debugf("Monitor %s status unchanged (%d), skipping update", monitorID, newStatus)
		return
	}

	// Update monitor status in database
	updateModel := &PartialUpdateDto{
		Status: &newStatus,
	}

	_, err = l.monitorService.UpdatePartialAnyWorkspace(ctx, monitorID, updateModel, true)
	if err != nil {
		l.logger.Errorf("Failed to update monitor %s status to %d: %v", monitorID, newStatus, err)
		return
	}

	l.logger.Infof("Successfully updated monitor %s status from %d to %d", monitorID, currentMonitor.Status, newStatus)

	// Roll the change up to the monitor's group, if it has one: the group follows its members, and
	// the service publishes the group's own change as it does for any monitor. A group has no
	// parent, so rolling a group up returns nothing and the event stops: this cannot recurse.
	if _, err := l.monitorService.RollupGroupStatusAnyWorkspace(ctx, monitorID); err != nil {
		l.logger.Errorf("Failed to roll the status of monitor %s up to its group: %v", monitorID, err)
	}
}
