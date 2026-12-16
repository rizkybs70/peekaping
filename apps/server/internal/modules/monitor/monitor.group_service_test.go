package monitor

import (
	"context"
	"testing"

	"peekaping/internal/modules/shared"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func parentPtr(id string) *string { return &id }

func childCreateDto(monitorType string, parentID *string) *CreateUpdateDto {
	return &CreateUpdateDto{
		Type:     monitorType,
		Name:     "Child monitor",
		ParentID: parentID,
		// A request that names a parent has the field, which is what tells an update to move the
		// monitor from what an update that clears it (a null) does
		parentIDSet:    parentID != nil,
		Interval:       60,
		Timeout:        16,
		MaxRetries:     3,
		RetryInterval:  60,
		ResendInterval: 0,
		Active:         true,
	}
}

// A request that leaves parent_id out keeps the monitor's group, and a request that sends it as
// null takes the monitor out of it: the two are the same nil pointer, so presence decides.
func TestMonitorService_ResolveParentTellsAnOmittedParentFromANull(t *testing.T) {
	ctx := context.Background()
	service, repo, _, _, _, _, _, _ := setupMonitorService()
	inGroup := parentPtr("group-1")
	repo.On("FindByID", ctx, testWorkspace, "group-2").Return(&Model{ID: "group-2", Type: shared.MonitorTypeGroup}, nil)

	omitted, err := service.resolveParent(ctx, testWorkspace, "child-1", nil, false, inGroup)
	require.NoError(t, err)
	assert.Equal(t, inGroup, omitted, "a request that says nothing about the parent keeps the group")

	cleared, err := service.resolveParent(ctx, testWorkspace, "child-1", nil, true, inGroup)
	require.NoError(t, err)
	assert.Nil(t, cleared, "a null parent_id takes the monitor out of its group")

	named, err := service.resolveParent(ctx, testWorkspace, "child-1", parentPtr("group-2"), true, inGroup)
	require.NoError(t, err)
	require.NotNil(t, named)
	assert.Equal(t, "group-2", *named, "a named parent moves the monitor to that group")
}

// A parent has to be a group of the same workspace. A group may itself be a member of a group, as in
// Uptime Kuma, where groups nest: what a parent must never be is inside the monitor it would hold,
// and a monitor is never its own parent.
func TestMonitorService_ACreateRefusesAParentThatIsNotUsable(t *testing.T) {
	ctx := context.Background()

	t.Run("a parent that doesn't exist in the workspace", func(t *testing.T) {
		service, repo, _, _, _, _, _, _ := setupMonitorService()
		repo.On("FindByID", ctx, testWorkspace, "ghost").Return((*Model)(nil), nil)

		_, err := service.Create(ctx, testWorkspace, childCreateDto("http", parentPtr("ghost")))

		var invalid *InvalidParentError
		require.ErrorAs(t, err, &invalid)
		repo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything, mock.Anything)
	})

	t.Run("a parent that isn't a group", func(t *testing.T) {
		service, repo, _, _, _, _, _, _ := setupMonitorService()
		repo.On("FindByID", ctx, testWorkspace, "plain").Return(&Model{ID: "plain", Type: "http"}, nil)

		_, err := service.Create(ctx, testWorkspace, childCreateDto("http", parentPtr("plain")))

		var invalid *InvalidParentError
		require.ErrorAs(t, err, &invalid)
		repo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything, mock.Anything)
	})
}

// A group inside a group is what Uptime Kuma allows: the parent is a group of its own, and the
// monitor is stored with its id as its parent.
func TestMonitorService_AGroupMayBelongToAGroup(t *testing.T) {
	ctx := context.Background()

	t.Run("a monitor inside a group that is nested itself", func(t *testing.T) {
		service, repo, _, _, _, _, _, _ := setupMonitorService()
		nested := &Model{ID: "nested", Type: shared.MonitorTypeGroup, ParentID: parentPtr("outer")}
		repo.On("FindByID", ctx, testWorkspace, "nested").Return(nested, nil)
		var saved *Model
		repo.On("Create", inTx, testWorkspace, mock.Anything).Run(func(args mock.Arguments) {
			saved = args.Get(2).(*Model)
		}).Return(&Model{ID: "child-1"}, nil)

		_, err := service.Create(ctx, testWorkspace, childCreateDto("http", parentPtr("nested")))

		require.NoError(t, err)
		require.NotNil(t, saved)
		require.NotNil(t, saved.ParentID)
		assert.Equal(t, "nested", *saved.ParentID)
	})

	t.Run("a group inside another group", func(t *testing.T) {
		service, repo, _, _, _, _, _, _ := setupMonitorService()
		repo.On("FindByID", ctx, testWorkspace, "outer").Return(&Model{ID: "outer", Type: shared.MonitorTypeGroup}, nil)
		var saved *Model
		repo.On("Create", inTx, testWorkspace, mock.Anything).Run(func(args mock.Arguments) {
			saved = args.Get(2).(*Model)
		}).Return(&Model{ID: "inner"}, nil)

		_, err := service.Create(ctx, testWorkspace, childCreateDto(shared.MonitorTypeGroup, parentPtr("outer")))

		require.NoError(t, err)
		require.NotNil(t, saved)
		require.NotNil(t, saved.ParentID)
		assert.Equal(t, "outer", *saved.ParentID, "groups nest")
	})
}

// A monitor created in a group is stored with the group's id as its parent.
func TestMonitorService_ACreateWithAGroupParentBelongsToIt(t *testing.T) {
	ctx := context.Background()
	service, repo, _, _, _, _, _, _ := setupMonitorService()
	repo.On("FindByID", ctx, testWorkspace, "group-1").Return(&Model{ID: "group-1", Type: shared.MonitorTypeGroup}, nil)
	var saved *Model
	repo.On("Create", inTx, testWorkspace, mock.Anything).Run(func(args mock.Arguments) {
		saved = args.Get(2).(*Model)
	}).Return(&Model{ID: "child-1"}, nil)

	_, err := service.Create(ctx, testWorkspace, childCreateDto("http", parentPtr("group-1")))

	require.NoError(t, err)
	require.NotNil(t, saved)
	require.NotNil(t, saved.ParentID)
	assert.Equal(t, "group-1", *saved.ParentID)
}

// A group is never checked: it takes no probe, and it has no config to validate.
func TestMonitorService_AGroupIsCreatedWithNoProbeAndNoConfig(t *testing.T) {
	ctx := context.Background()
	service, repo, _, _, _, _, _, _ := setupMonitorService()
	var saved *Model
	repo.On("Create", inTx, testWorkspace, mock.Anything).Run(func(args mock.Arguments) {
		saved = args.Get(2).(*Model)
	}).Return(&Model{ID: "group-1"}, nil)

	_, err := service.Create(ctx, testWorkspace, childCreateDto(shared.MonitorTypeGroup, nil))

	require.NoError(t, err)
	require.NotNil(t, saved)
	assert.Equal(t, shared.MonitorTypeGroup, saved.Type)
	assert.Nil(t, saved.ParentID)
	assert.Empty(t, saved.ProbeIDs, "a group takes no probe")
	assert.NoError(t, service.ValidateMonitorConfig(shared.MonitorTypeGroup, `{"anything":true}`))
}

// A group that is turned into another monitor type lets go of what it held: its members become
// top-level monitors, as in Uptime Kuma, where a group turned into another type has no children left.
func TestMonitorService_ATypeChangeAwayFromGroupFreesItsMembers(t *testing.T) {
	ctx := context.Background()
	service, repo, _, _, _, _, _, _ := setupMonitorService()
	const monitorID = "monitor-1"
	config := `{"url":"https://example.com/health","method":"GET","encoding":"json","accepted_statuscodes":["2XX"],"authMethod":"none"}`
	asGroup := &Model{ID: monitorID, Type: shared.MonitorTypeGroup, WorkspaceID: testWorkspace}
	asHTTP := &Model{ID: monitorID, Type: "http", WorkspaceID: testWorkspace, Config: config}
	repo.On("FindByID", inTx, testWorkspace, monitorID).Return(asGroup, nil).Once()
	repo.On("FindByID", inTx, testWorkspace, monitorID).Return(asHTTP, nil)
	repo.On("UpdatePartial", inTx, testWorkspace, monitorID, mock.Anything).Return(nil)
	repo.On("FreeGroupMembers", inTx, testWorkspace, monitorID).Return(nil).Once()
	monitorType := "http"

	result, err := service.UpdatePartial(ctx, testWorkspace, monitorID, &PartialUpdateDto{Type: &monitorType, Config: &config}, true)

	require.NoError(t, err)
	assert.Equal(t, "http", result.Type)
	repo.AssertCalled(t, "FreeGroupMembers", inTx, testWorkspace, monitorID)
}

// A monitor can't be made its own group, and a group can't be moved inside itself: both would leave
// a loop of parents (what Uptime Kuma refuses as an invalid monitor group).
func TestMonitorService_AnUpdateRefusesItselfAsItsParent(t *testing.T) {
	ctx := context.Background()
	service, repo, _, _, _, _, _, _ := setupMonitorService()
	repo.On("FindByID", inTx, testWorkspace, "monitor-1").Return(&Model{ID: "monitor-1", Type: "http", WorkspaceID: testWorkspace}, nil)

	_, err := service.UpdateFull(ctx, testWorkspace, "monitor-1", childCreateDto("http", parentPtr("monitor-1")))

	var invalid *InvalidParentError
	require.ErrorAs(t, err, &invalid)
	repo.AssertNotCalled(t, "UpdateFull", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// A group can't be moved into a group that is already inside it: the walk up from the wanted parent
// meets the monitor itself, which is the cycle Uptime Kuma refuses.
func TestMonitorService_AnUpdateRefusesAGroupThatIsAlreadyInsideIt(t *testing.T) {
	ctx := context.Background()
	service, repo, _, _, _, _, _, _ := setupMonitorService()
	repo.On("FindByID", inTx, testWorkspace, "inner").Return(&Model{ID: "inner", Type: shared.MonitorTypeGroup, WorkspaceID: testWorkspace}, nil)
	repo.On("FindByID", inTx, testWorkspace, "outer").Return(&Model{ID: "outer", Type: shared.MonitorTypeGroup, WorkspaceID: testWorkspace, ParentID: parentPtr("inner")}, nil)

	_, err := service.UpdateFull(ctx, testWorkspace, "inner", childCreateDto(shared.MonitorTypeGroup, parentPtr("outer")))

	var invalid *InvalidParentError
	require.ErrorAs(t, err, &invalid)
	repo.AssertNotCalled(t, "UpdateFull", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// Deleting a group frees its members; deleting any other monitor frees nothing.
func TestMonitorService_DeletingAGroupFreesItsMembersOnly(t *testing.T) {
	ctx := context.Background()

	t.Run("a group's members are freed", func(t *testing.T) {
		service, repo, heartbeats, _, notifications, tags, _, stats := setupMonitorService()
		repo.On("FindByID", inTx, testWorkspace, "group-1").Return(&Model{ID: "group-1", Type: shared.MonitorTypeGroup}, nil)
		repo.On("FreeGroupMembers", inTx, testWorkspace, "group-1").Return(nil).Once()
		heartbeats.On("DeleteByMonitorID", inTx, "group-1").Return(nil)
		stats.On("DeleteByMonitorID", inTx, "group-1").Return(nil)
		repo.On("Delete", inTx, testWorkspace, "group-1").Return(nil)
		notifications.On("DeleteByMonitorID", inTx, "group-1").Return(nil)
		tags.On("DeleteByMonitorID", inTx, "group-1").Return(nil)

		require.NoError(t, service.Delete(ctx, testWorkspace, "group-1", false))
		repo.AssertCalled(t, "FreeGroupMembers", inTx, testWorkspace, "group-1")
	})

	t.Run("an ordinary monitor frees nothing", func(t *testing.T) {
		service, repo, heartbeats, _, notifications, tags, _, stats := setupMonitorService()
		repo.On("FindByID", inTx, testWorkspace, "monitor-1").Return(&Model{ID: "monitor-1", Type: "http"}, nil)
		heartbeats.On("DeleteByMonitorID", inTx, "monitor-1").Return(nil)
		stats.On("DeleteByMonitorID", inTx, "monitor-1").Return(nil)
		repo.On("Delete", inTx, testWorkspace, "monitor-1").Return(nil)
		notifications.On("DeleteByMonitorID", inTx, "monitor-1").Return(nil)
		tags.On("DeleteByMonitorID", inTx, "monitor-1").Return(nil)

		require.NoError(t, service.Delete(ctx, testWorkspace, "monitor-1", false))
		repo.AssertNotCalled(t, "FreeGroupMembers", mock.Anything, mock.Anything, mock.Anything)
	})
}

// A delete with deleteChildren takes everything the group holds, however deep, and takes what a
// group holds before the group itself: the deepest member goes first.
func TestMonitorService_DeletingAGroupWithItsChildren(t *testing.T) {
	ctx := context.Background()
	service, repo, heartbeats, _, notifications, tags, _, stats := setupMonitorService()
	repo.On("FindByID", inTx, testWorkspace, "outer").Return(&Model{ID: "outer", Type: shared.MonitorTypeGroup}, nil)
	// parents before their own children, as the repository gives them
	repo.On("DescendantIDs", inTx, testWorkspace, "outer").Return([]string{"inner", "member"}, nil).Once()

	var order []string
	for _, id := range []string{"outer", "inner", "member"} {
		id := id
		heartbeats.On("DeleteByMonitorID", inTx, id).Return(nil)
		stats.On("DeleteByMonitorID", inTx, id).Return(nil)
		repo.On("Delete", inTx, testWorkspace, id).Run(func(mock.Arguments) { order = append(order, id) }).Return(nil)
		notifications.On("DeleteByMonitorID", inTx, id).Return(nil)
		tags.On("DeleteByMonitorID", inTx, id).Return(nil)
	}

	require.NoError(t, service.Delete(ctx, testWorkspace, "outer", true))

	assert.Equal(t, []string{"member", "inner", "outer"}, order, "what the group holds goes before the group")
	repo.AssertNotCalled(t, "FreeGroupMembers", mock.Anything, mock.Anything, mock.Anything)
}
