package monitor

import (
	"context"
	"testing"

	"peekaping/internal/modules/shared"
	"peekaping/internal/modules/workspace"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// groupMonitor is a monitor of type group: it is never checked, and it holds other monitors
func groupMonitor(name string) *shared.Monitor {
	monitor := createTestMonitor(name, true, shared.MonitorStatusPending)
	monitor.Type = shared.MonitorTypeGroup
	return monitor
}

// childOf is a monitor that belongs to the group
func childOf(name, groupID string) *shared.Monitor {
	monitor := monitorOn(name, true)
	monitor.ParentID = &groupID
	return monitor
}

// storedStatusOf is the monitor's stored status
func storedStatusOf(t *testing.T, repo MonitorRepository, id string) shared.MonitorStatus {
	t.Helper()
	found, err := repo.FindByID(context.Background(), testWorkspace, id)
	require.NoError(t, err)
	require.NotNil(t, found)
	return found.Status
}

// A member going Down takes its group Down, and going back Up takes it Up again, and a rollup with
// nothing changed answers nothing so that no event is published for it.
func TestRollupTakesTheGroupDownAndBackUpWithItsMember(t *testing.T) {
	forEachSQLBackend(t, func(t *testing.T, db *bun.DB) {
		repo := NewSQLRepository(db)
		ctx := context.Background()
		group, err := repo.Create(ctx, testWorkspace, groupMonitor("Group"))
		require.NoError(t, err)
		member, err := repo.Create(ctx, testWorkspace, childOf("Member", group.ID))
		require.NoError(t, err)
		assert.Equal(t, shared.MonitorStatusPending, group.Status, "a group starts Pending")

		down := shared.MonitorStatusDown
		require.NoError(t, repo.UpdatePartial(ctx, testWorkspace, member.ID, &UpdateModel{Status: &down}))
		change, err := repo.RollupGroupStatusAnyWorkspace(ctx, member.ID)
		require.NoError(t, err)
		require.NotNil(t, change)
		assert.Equal(t, group.ID, change.GroupID)
		assert.Equal(t, shared.MonitorStatusPending, change.Previous)
		assert.Equal(t, shared.MonitorStatusDown, change.Status)
		assert.Equal(t, shared.MonitorStatusDown, storedStatusOf(t, repo, group.ID), "the group is stored Down")

		change, err = repo.RollupGroupStatusAnyWorkspace(ctx, member.ID)
		require.NoError(t, err)
		assert.Nil(t, change, "a rollup that changes nothing answers nothing, so no event is published")

		up := shared.MonitorStatusUp
		require.NoError(t, repo.UpdatePartial(ctx, testWorkspace, member.ID, &UpdateModel{Status: &up}))
		change, err = repo.RollupGroupStatusAnyWorkspace(ctx, member.ID)
		require.NoError(t, err)
		require.NotNil(t, change)
		assert.Equal(t, shared.MonitorStatusUp, change.Status)
		assert.Equal(t, shared.MonitorStatusUp, storedStatusOf(t, repo, group.ID), "the group is stored Up again")
	})
}

// A group with no member has nothing to add up, so it stays Pending, and rolling the group itself up
// finds no parent: a group has none, which is where the listener's recursion ends.
func TestAGroupWithNoMembersStaysPending(t *testing.T) {
	forEachSQLBackend(t, func(t *testing.T, db *bun.DB) {
		repo := NewSQLRepository(db)
		ctx := context.Background()
		group, err := repo.Create(ctx, testWorkspace, groupMonitor("Empty group"))
		require.NoError(t, err)

		assert.Equal(t, shared.MonitorStatusPending, storedStatusOf(t, repo, group.ID))

		change, err := repo.RollupGroupStatusAnyWorkspace(ctx, group.ID)
		require.NoError(t, err)
		assert.Nil(t, change, "a group has no parent, so rolling it up has nothing to publish")
		assert.Equal(t, shared.MonitorStatusPending, storedStatusOf(t, repo, group.ID), "and it is still Pending")
	})
}

// Deleting a group does not take its members with it: its members are freed, their parent back to
// NULL, and stay as top-level monitors.
func TestDeletingAGroupFreesItsMembers(t *testing.T) {
	forEachSQLBackend(t, func(t *testing.T, db *bun.DB) {
		repo := NewSQLRepository(db)
		ctx := context.Background()
		group, err := repo.Create(ctx, testWorkspace, groupMonitor("Group"))
		require.NoError(t, err)
		member, err := repo.Create(ctx, testWorkspace, childOf("Member", group.ID))
		require.NoError(t, err)
		require.NotNil(t, mustFind(t, repo, member.ID).ParentID, "the member belongs to the group to begin with")

		require.NoError(t, repo.FreeGroupMembers(ctx, testWorkspace, group.ID))
		require.NoError(t, repo.Delete(ctx, testWorkspace, group.ID))

		freed := mustFind(t, repo, member.ID)
		require.NotNil(t, freed, "a group's member is not deleted with it")
		assert.Nil(t, freed.ParentID, "and its parent is back to NULL")
	})
}

// A group is never checked: even a probe row that points at it leaves it out of the monitors a
// probe runs.
func TestAGroupIsNotAmongTheMonitorsAProbeRuns(t *testing.T) {
	forEachSQLBackend(t, func(t *testing.T, db *bun.DB) {
		repo := NewSQLRepository(db)
		ctx := context.Background()
		addProbe(t, db, "frankfurt")
		group, err := repo.Create(ctx, testWorkspace, groupMonitor("Group"))
		require.NoError(t, err)
		// A probe row the group should never have, to prove the list filters the type, not the rows
		_, err = db.Exec("INSERT INTO monitor_probes (monitor_id, probe_id) VALUES (?, ?)", group.ID, "frankfurt")
		require.NoError(t, err)
		member, err := repo.Create(ctx, testWorkspace, monitorOn("Checkout", true, "frankfurt"))
		require.NoError(t, err)

		active, err := repo.FindActiveByProbeAnyWorkspace(ctx, "frankfurt", 0, 10)
		require.NoError(t, err)
		assert.Contains(t, idsOf(active), member.ID, "an ordinary monitor is still checked")
		assert.NotContains(t, idsOf(active), group.ID, "a group is never checked, whatever probe row it has")
	})
}

// A write that adds a member to a group rolls the group up by its own id: the group counts the new
// member straight away, rather than waiting for that member's next status change, and an id that
// isn't a group answers nothing.
func TestRollingUpAGroupByIDCountsAMemberAddedAfterTheLastStatusChange(t *testing.T) {
	forEachSQLBackend(t, func(t *testing.T, db *bun.DB) {
		repo := NewSQLRepository(db)
		ctx := context.Background()
		group, err := repo.Create(ctx, testWorkspace, groupMonitor("Group"))
		require.NoError(t, err)
		assert.Equal(t, shared.MonitorStatusPending, storedStatusOf(t, repo, group.ID), "a group with no member is Pending")

		member := childOf("Member", group.ID)
		member.Status = shared.MonitorStatusUp
		_, err = repo.Create(ctx, testWorkspace, member)
		require.NoError(t, err)

		change, err := repo.RollupGroupByID(ctx, testWorkspace, group.ID)
		require.NoError(t, err)
		require.NotNil(t, change, "the group follows the member it just gained")
		assert.Equal(t, group.ID, change.GroupID)
		assert.Equal(t, shared.MonitorStatusPending, change.Previous)
		assert.Equal(t, shared.MonitorStatusUp, change.Status)
		assert.Equal(t, shared.MonitorStatusUp, storedStatusOf(t, repo, group.ID))

		plain, err := repo.Create(ctx, testWorkspace, createTestMonitor("Plain", true, shared.MonitorStatusUp))
		require.NoError(t, err)
		change, err = repo.RollupGroupByID(ctx, testWorkspace, plain.ID)
		require.NoError(t, err)
		assert.Nil(t, change, "a monitor that isn't a group has nothing to roll up")

		_, err = repo.RollupGroupByID(ctx, workspace.ID("1f1d8e4a-0000-4000-8000-000000000000"), group.ID)
		assert.ErrorIs(t, err, ErrMonitorNotFound, "another workspace's group is not this workspace's to roll up")
	})
}
