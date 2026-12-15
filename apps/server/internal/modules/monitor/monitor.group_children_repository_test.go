package monitor

import (
	"context"
	"testing"
	"time"

	"peekaping/internal/modules/heartbeat"
	"peekaping/internal/modules/shared"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// groupMembersFor is what a group's check reads in the tests that do not run one: no members, which
// a group reports as Pending
type groupMembersFor []shared.GroupChildStatus

func (g groupMembersFor) GroupChildren(context.Context, string, string) ([]shared.GroupChildStatus, error) {
	return g, nil
}

// GroupChildren is what a group's check reads: its members with the status of each one's last
// heartbeat, in the order the members were created. A member that has never been checked has no
// status, which the check reads as pending.
func TestGroupChildrenReadsTheMembersAndTheirLastHeartbeats(t *testing.T) {
	forEachSQLBackend(t, func(t *testing.T, db *bun.DB) {
		repo := NewSQLRepository(db)
		heartbeats := heartbeat.NewSQLRepository(db)
		ctx := context.Background()

		group, err := repo.Create(ctx, testWorkspace, groupMonitor("Group"))
		require.NoError(t, err)
		up, err := repo.Create(ctx, testWorkspace, childOf("Api", group.ID))
		require.NoError(t, err)
		never, err := repo.Create(ctx, testWorkspace, childOf("Cache", group.ID))
		require.NoError(t, err)
		down, err := repo.Create(ctx, testWorkspace, childOf("Db", group.ID))
		require.NoError(t, err)
		// A monitor that is not a member, and a member of another workspace: neither is read
		_, err = repo.Create(ctx, testWorkspace, monitorOn("Stranger", true))
		require.NoError(t, err)
		elsewhere, err := repo.Create(ctx, otherWorkspace, monitorOn("Elsewhere", true))
		require.NoError(t, err)
		foreign, err := repo.Create(ctx, otherWorkspace, groupMonitor("Other group"))
		require.NoError(t, err)
		foreignMember, err := repo.Create(ctx, otherWorkspace, childOf("Foreign member", foreign.ID))
		require.NoError(t, err)

		// The repositories time a heartbeat when they save it, so the older one goes first
		record := func(monitorID string, status shared.MonitorStatus, ago time.Duration) {
			_, err := heartbeats.Create(ctx, &heartbeat.Model{MonitorID: monitorID, Status: status, Time: time.Now().UTC().Add(-ago)})
			require.NoError(t, err)
		}
		record(up.ID, shared.MonitorStatusDown, 2*time.Minute)
		record(up.ID, shared.MonitorStatusUp, time.Minute)
		record(down.ID, shared.MonitorStatusDown, time.Minute)
		record(elsewhere.ID, shared.MonitorStatusUp, time.Minute)
		record(foreignMember.ID, shared.MonitorStatusDown, time.Minute)

		children, err := repo.GroupChildren(ctx, testWorkspace, group.ID)
		require.NoError(t, err)

		require.Len(t, children, 3, "only the group's own members are read")
		assert.Equal(t, []string{up.ID, never.ID, down.ID}, []string{children[0].ID, children[1].ID, children[2].ID},
			"the members are read in the order they were created")
		assert.Equal(t, []string{"Api", "Cache", "Db"}, []string{children[0].Name, children[1].Name, children[2].Name})

		assert.True(t, children[0].HasBeat, "Api has a heartbeat")
		assert.Equal(t, shared.MonitorStatusUp, children[0].Status, "the latest heartbeat is the one read")
		assert.False(t, children[1].HasBeat, "Cache has never been checked")
		assert.True(t, children[2].HasBeat)
		assert.Equal(t, shared.MonitorStatusDown, children[2].Status)
	})
}

// A paused member is read too: the rollup is what ignores it, so that a group keeps its own reading
// of its members.
func TestGroupChildrenReadsPausedMembers(t *testing.T) {
	forEachSQLBackend(t, func(t *testing.T, db *bun.DB) {
		repo := NewSQLRepository(db)
		heartbeats := heartbeat.NewSQLRepository(db)
		ctx := context.Background()

		group, err := repo.Create(ctx, testWorkspace, groupMonitor("Group"))
		require.NoError(t, err)
		paused := monitorOn("Paused", false)
		paused.ParentID = &group.ID
		stored, err := repo.Create(ctx, testWorkspace, paused)
		require.NoError(t, err)
		_, err = heartbeats.Create(ctx, &heartbeat.Model{MonitorID: stored.ID, Status: shared.MonitorStatusDown, Time: time.Now().UTC()})
		require.NoError(t, err)

		children, err := repo.GroupChildren(ctx, testWorkspace, group.ID)
		require.NoError(t, err)

		require.Len(t, children, 1)
		assert.False(t, children[0].Active, "the member is paused, which the rollup reads")
		assert.Equal(t, shared.MonitorStatusDown, children[0].Status)
	})
}

// A group with no members is a group whose check reads nothing, which the rollup reports as Pending.
func TestGroupChildrenOfAGroupWithNoMembers(t *testing.T) {
	forEachSQLBackend(t, func(t *testing.T, db *bun.DB) {
		repo := NewSQLRepository(db)
		group, err := repo.Create(context.Background(), testWorkspace, groupMonitor("Empty"))
		require.NoError(t, err)

		children, err := repo.GroupChildren(context.Background(), testWorkspace, group.ID)
		require.NoError(t, err)

		assert.Empty(t, children)
	})
}
