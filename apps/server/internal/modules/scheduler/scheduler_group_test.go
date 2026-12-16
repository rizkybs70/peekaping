package scheduler

import (
	"context"
	"testing"
	"time"

	"peekaping/internal/modules/healthcheck/executor"
	"peekaping/internal/modules/shared"

	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
)

// membersFor is a group's members, as the group executor reads them
type membersFor []shared.GroupChildStatus

func (m membersFor) GroupChildren(context.Context, string, string) ([]shared.GroupChildStatus, error) {
	return m, nil
}

// A group monitor is checked like any other monitor: the scheduler runs its check on its own
// interval, and what the check reports is ingested as the group's own heartbeat. This is what makes
// a group notify on its own transitions, the way Uptime Kuma's group does.
func TestScheduler_RunsAGroupsCheckAndIngestsItsRollup(t *testing.T) {
	t.Parallel()
	members := membersFor{
		{ID: "a", Name: "Api", Active: true, HasBeat: true, Status: shared.MonitorStatusUp},
		{ID: "b", Name: "Db", Active: true, HasBeat: true, Status: shared.MonitorStatusDown},
	}
	registry := executor.NewExecutorRegistry(zap.NewNop().Sugar(), executor.WithGroupChildren(members))
	h := newHarness(t, func(cfg *Config) { cfg.Executors = registry })
	h.db.put(monitorWith("group", ofType(shared.MonitorTypeGroup), withInterval(day)))

	h.start()

	eventually(t, 2*time.Second, func() bool { return h.ingestedFor("group") == 1 }, "the group's check runs and is ingested")
	result := h.ingest.ingested()[0]
	assert.Equal(t, "group", result.MonitorID)
	assert.Equal(t, shared.MonitorStatusDown, result.Status)
	assert.Equal(t, "Child monitors down: Db", result.Message)
}

// An empty group is checked too, and its check reports Pending, as Uptime Kuma's does.
func TestScheduler_RunsAnEmptyGroupsCheck(t *testing.T) {
	t.Parallel()
	registry := executor.NewExecutorRegistry(zap.NewNop().Sugar(), executor.WithGroupChildren(membersFor{}))
	h := newHarness(t, func(cfg *Config) { cfg.Executors = registry })
	h.db.put(monitorWith("empty", ofType(shared.MonitorTypeGroup), withInterval(day)))

	h.start()

	eventually(t, 2*time.Second, func() bool { return h.ingestedFor("empty") == 1 }, "the empty group's check runs")
	result := h.ingest.ingested()[0]
	assert.Equal(t, shared.MonitorStatusPending, result.Status)
	assert.Equal(t, "Group empty", result.Message)
}
