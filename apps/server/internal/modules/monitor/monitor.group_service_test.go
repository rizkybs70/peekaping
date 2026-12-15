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

	omitted, err := service.resolveParent(ctx, testWorkspace, "child-1", "http", nil, false, inGroup)
	require.NoError(t, err)
	assert.Equal(t, inGroup, omitted, "a request that says nothing about the parent keeps the group")

	cleared, err := service.resolveParent(ctx, testWorkspace, "child-1", "http", nil, true, inGroup)
	require.NoError(t, err)
	assert.Nil(t, cleared, "a null parent_id takes the monitor out of its group")

	named, err := service.resolveParent(ctx, testWorkspace, "child-1", "http", parentPtr("group-2"), true, inGroup)
	require.NoError(t, err)
	require.NotNil(t, named)
	assert.Equal(t, "group-2", *named, "a named parent moves the monitor to that group")
}

// A parent has to be a group of the same workspace that is not a member itself, and a group has no
// parent of its own: each of those is refused, so that groups can't nest and never point at nothing.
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

	t.Run("a parent that is a member of another group", func(t *testing.T) {
		service, repo, _, _, _, _, _, _ := setupMonitorService()
		nested := &Model{ID: "nested", Type: shared.MonitorTypeGroup, ParentID: parentPtr("outer")}
		repo.On("FindByID", ctx, testWorkspace, "nested").Return(nested, nil)

		_, err := service.Create(ctx, testWorkspace, childCreateDto("http", parentPtr("nested")))

		var invalid *InvalidParentError
		require.ErrorAs(t, err, &invalid)
		repo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything, mock.Anything)
	})

	t.Run("a group that names a parent", func(t *testing.T) {
		service, repo, _, _, _, _, _, _ := setupMonitorService()

		_, err := service.Create(ctx, testWorkspace, childCreateDto(shared.MonitorTypeGroup, parentPtr("group")))

		var invalid *InvalidParentError
		require.ErrorAs(t, err, &invalid)
		repo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything, mock.Anything)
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

// A monitor can't be made its own group.
func TestMonitorService_AnUpdateRefusesItselfAsItsParent(t *testing.T) {
	ctx := context.Background()
	service, repo, _, _, _, _, _, _ := setupMonitorService()
	repo.On("FindByID", inTx, testWorkspace, "monitor-1").Return(&Model{ID: "monitor-1", Type: "http", WorkspaceID: testWorkspace}, nil)

	_, err := service.UpdateFull(ctx, testWorkspace, "monitor-1", childCreateDto("http", parentPtr("monitor-1")))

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

		require.NoError(t, service.Delete(ctx, testWorkspace, "group-1"))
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

		require.NoError(t, service.Delete(ctx, testWorkspace, "monitor-1"))
		repo.AssertNotCalled(t, "FreeGroupMembers", mock.Anything, mock.Anything, mock.Anything)
	})
}
