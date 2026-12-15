package monitor

import (
	"context"
	"testing"

	"peekaping/internal/modules/shared"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// groupMonitor is a monitor of type group: its own check reads the monitors it holds, and it is
// never assigned to a probe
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

// A group is checked by the server itself, and never by a probe: even a probe row that points at it
// leaves it out of the monitors a remote probe runs, while the local probe keeps it, so that its own
// check keeps running.
func TestAGroupIsCheckedByTheServerAndNotByAProbe(t *testing.T) {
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

		remote, err := repo.FindActiveByProbeAnyWorkspace(ctx, "frankfurt", 0, 10)
		require.NoError(t, err)
		assert.Contains(t, idsOf(remote), member.ID, "an ordinary monitor is still checked by its probe")
		assert.NotContains(t, idsOf(remote), group.ID, "a group is never run by a probe, whatever probe row it has")

		local, err := repo.FindActiveByProbeAnyWorkspace(ctx, shared.LocalProbeID, 0, 10)
		require.NoError(t, err)
		assert.Contains(t, idsOf(local), group.ID, "the server's own scheduler runs the group's check")
	})
}

// A group's descendants are everything it holds, however deep, parents before their own children,
// and nothing outside it: what a recursive delete takes with the group.
func TestAGroupsDescendantsAreEverythingItHolds(t *testing.T) {
	forEachSQLBackend(t, func(t *testing.T, db *bun.DB) {
		repo := NewSQLRepository(db)
		ctx := context.Background()
		outer, err := repo.Create(ctx, testWorkspace, groupMonitor("Outer"))
		require.NoError(t, err)
		innerSpec := groupMonitor("Inner")
		innerSpec.ParentID = &outer.ID
		inner, err := repo.Create(ctx, testWorkspace, innerSpec)
		require.NoError(t, err)
		member, err := repo.Create(ctx, testWorkspace, childOf("Member", inner.ID))
		require.NoError(t, err)
		elsewhere, err := repo.Create(ctx, testWorkspace, monitorOn("Elsewhere", true))
		require.NoError(t, err)

		ids, err := repo.DescendantIDs(ctx, testWorkspace, outer.ID)

		require.NoError(t, err)
		assert.Equal(t, []string{inner.ID, member.ID}, ids, "parents before their children, and nothing outside the group")
		assert.NotContains(t, ids, elsewhere.ID)
	})
}

// A group that holds nothing is still checked: its check reports Pending ("Group empty"), and its
// stored status starts there.
func TestAGroupWithNoMembersStaysPending(t *testing.T) {
	forEachSQLBackend(t, func(t *testing.T, db *bun.DB) {
		repo := NewSQLRepository(db)
		ctx := context.Background()
		group, err := repo.Create(ctx, testWorkspace, groupMonitor("Empty group"))
		require.NoError(t, err)

		assert.Equal(t, shared.MonitorStatusPending, storedStatusOf(t, repo, group.ID))
	})
}
