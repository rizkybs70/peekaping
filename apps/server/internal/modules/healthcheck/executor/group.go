package executor

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"peekaping/internal/modules/shared"

	"go.uber.org/zap"
)

// GroupChildrenReader reads the members of a group monitor with the status of each one's last
// heartbeat. A group's check runs where the group runs, and a group is never assigned to a probe, so
// the server provides this from its storage. A registry built without a reader, as a probe's is,
// answers a group check with a Down instead of running it.
type GroupChildrenReader interface {
	GroupChildren(ctx context.Context, workspaceID string, groupID string) ([]shared.GroupChildStatus, error)
}

// GroupExecutor is the check of a monitor of type group. It dials nothing: it reads the last
// statuses of the monitors that belong to the group and adds them up the way Uptime Kuma does (see
// shared.GroupRollup). The heartbeat of the group is therefore the group's own, and the
// notifications of the group follow from it like any other monitor's.
type GroupExecutor struct {
	logger   *zap.SugaredLogger
	children GroupChildrenReader
}

func NewGroupExecutor(logger *zap.SugaredLogger) *GroupExecutor {
	return &GroupExecutor{logger: logger}
}

// UseChildren gives the executor the reader its checks read the group's members with
func (g *GroupExecutor) UseChildren(children GroupChildrenReader) {
	g.children = children
}

// groupConfig is the config of a group monitor: a group carries none of its own. The monitor form
// sends the fields of every other type along with the type, so a group's config is read as a plain
// object and its contents are ignored, as Uptime Kuma ignores them.
type groupConfig = map[string]any

func (g *GroupExecutor) Unmarshal(configJSON string) (any, error) {
	config := groupConfig{}
	if configJSON == "" {
		return &config, nil
	}
	if err := json.Unmarshal([]byte(configJSON), &config); err != nil {
		return nil, fmt.Errorf("failed to parse config: %w", err)
	}
	return &config, nil
}

// Validate accepts any config object, and the empty config a group usually has: a group has nothing
// to check, so there is nothing in its config to reject.
func (g *GroupExecutor) Validate(configJSON string) error {
	_, err := g.Unmarshal(configJSON)
	return err
}

// Execute reads the group's members and reports what they add up to. It dials nothing and takes no
// proxy.
func (g *GroupExecutor) Execute(ctx context.Context, m *Monitor, _ *Proxy) *Result {
	start := time.Now()

	if g.children == nil {
		// A group is never assigned to a probe, so this is a broken assignment rather than a
		// health problem of whatever the group holds: it is reported, not hidden.
		g.logger.Errorw("Group check ran without a reader for its members", "monitor_id", m.ID)
		return &Result{
			Status:    shared.MonitorStatusDown,
			Message:   "A group's check runs on the Peekaping server, not on a probe",
			StartTime: start,
			EndTime:   time.Now(),
		}
	}

	children, err := g.children.GroupChildren(ctx, string(m.WorkspaceID), m.ID)
	if err != nil {
		g.logger.Errorw("Failed to read the members of a group", "monitor_id", m.ID, "error", err)
		return &Result{
			Status:    shared.MonitorStatusDown,
			Message:   "Failed to read the group's members: " + err.Error(),
			StartTime: start,
			EndTime:   time.Now(),
		}
	}

	status, message := shared.GroupRollup(children)
	return &Result{
		Status:    status,
		Message:   message,
		StartTime: start,
		EndTime:   time.Now(),
	}
}
