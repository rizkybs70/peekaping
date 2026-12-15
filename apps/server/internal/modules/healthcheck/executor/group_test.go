package executor

import (
	"context"
	"errors"
	"strings"
	"testing"

	"peekaping/internal/modules/shared"

	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
)

// fakeGroupChildren is a GroupChildrenReader that answers with what the test gives it, and remembers
// what it was asked for.
type fakeGroupChildren struct {
	children []shared.GroupChildStatus
	err      error

	askedWorkspace string
	askedGroup     string
	asked          bool
}

func (f *fakeGroupChildren) GroupChildren(_ context.Context, workspaceID string, groupID string) ([]shared.GroupChildStatus, error) {
	f.asked, f.askedWorkspace, f.askedGroup = true, workspaceID, groupID
	return f.children, f.err
}

func newGroupMonitor() *Monitor {
	return &Monitor{ID: "group-1", WorkspaceID: "ws-1", Name: "Web", Type: shared.MonitorTypeGroup}
}

// TestGroupExecutorReportsWhatItsMembersAddUpTo is the group's check end to end: the executor reports
// the status and the message shared.GroupRollup gives, as the group's own heartbeat.
func TestGroupExecutorReportsWhatItsMembersAddUpTo(t *testing.T) {
	children := &fakeGroupChildren{children: []shared.GroupChildStatus{
		{ID: "a", Name: "Api", Active: true, HasBeat: true, Status: shared.MonitorStatusUp},
		{ID: "b", Name: "Db", Active: true, HasBeat: true, Status: shared.MonitorStatusDown},
	}}
	e := NewGroupExecutor(zap.NewNop().Sugar())
	e.UseChildren(children)

	result := e.Execute(context.Background(), newGroupMonitor(), nil)

	if result.Status != shared.MonitorStatusDown {
		t.Errorf("status = %v, want Down", result.Status)
	}
	if result.Message != "Child monitors down: Db" {
		t.Errorf("message = %q, want %q", result.Message, "Child monitors down: Db")
	}
	if result.EndTime.Before(result.StartTime) {
		t.Error("the check ended before it started")
	}
}

// TestGroupExecutorReadsTheMembersOfTheGroupItRunsFor keeps the rollup of one group out of another's
// members, and out of another workspace's.
func TestGroupExecutorReadsTheMembersOfTheGroupItRunsFor(t *testing.T) {
	children := &fakeGroupChildren{}
	e := NewGroupExecutor(zap.NewNop().Sugar())
	e.UseChildren(children)

	e.Execute(context.Background(), newGroupMonitor(), nil)

	if !children.asked {
		t.Fatal("the members were never read")
	}
	if children.askedGroup != "group-1" || children.askedWorkspace != "ws-1" {
		t.Errorf("read group %q of workspace %q, want group-1 of ws-1", children.askedGroup, children.askedWorkspace)
	}
}

// TestGroupExecutorWithoutAReaderReportsDown covers a group that is somehow assigned to a probe: the
// probe's registry has no reader, and the group says so rather than looking healthy.
func TestGroupExecutorWithoutAReaderReportsDown(t *testing.T) {
	e := NewGroupExecutor(zap.NewNop().Sugar())

	result := e.Execute(context.Background(), newGroupMonitor(), nil)

	if result.Status != shared.MonitorStatusDown {
		t.Errorf("status = %v, want Down", result.Status)
	}
	if !strings.Contains(result.Message, "server") {
		t.Errorf("message = %q, want it to say where a group's check runs", result.Message)
	}
}

// TestGroupExecutorReportsAFailedRead keeps a read that fails from looking like a healthy group.
func TestGroupExecutorReportsAFailedRead(t *testing.T) {
	children := &fakeGroupChildren{err: errors.New("no such table: heartbeats")}
	e := NewGroupExecutor(zap.NewNop().Sugar())
	e.UseChildren(children)

	result := e.Execute(context.Background(), newGroupMonitor(), nil)

	if result.Status != shared.MonitorStatusDown {
		t.Errorf("status = %v, want Down", result.Status)
	}
	if !strings.Contains(result.Message, "no such table") {
		t.Errorf("message = %q, want it to carry the read's error", result.Message)
	}
}

// TestGroupExecutorAcceptsTheConfigOfEveryMonitorType covers what the monitor form sends: a group
// carries no config of its own, and the fields of other types in it are ignored rather than refused.
func TestGroupExecutorAcceptsTheConfigOfEveryMonitorType(t *testing.T) {
	e := NewGroupExecutor(zap.NewNop().Sugar())

	for _, config := range []string{"", "{}", `{"check_cert_expiry":false}`, `{"url":"https://example.com","method":"GET"}`} {
		if err := e.Validate(config); err != nil {
			t.Errorf("Validate(%q) = %v, want nil", config, err)
		}
	}

	if err := e.Validate("{not json"); err == nil {
		t.Error("Validate of a broken config = nil, want an error")
	}
}

// TestTheGroupTypeIsTheServersOwn keeps the group's check where its members can be read: a registry
// built with a reader has the type, and a probe's registry, built without one, does not.
func TestTheGroupTypeIsTheServersOwn(t *testing.T) {
	server := NewExecutorRegistry(zap.NewNop().Sugar(), WithGroupChildren(&fakeGroupChildren{}))
	_, found := server.GetExecutor(shared.MonitorTypeGroup)
	assert.True(t, found, "the server's registry has the group monitor type")

	probe := NewExecutorRegistry(zap.NewNop().Sugar())
	_, found = probe.GetExecutor(shared.MonitorTypeGroup)
	assert.False(t, found, "a probe's registry has no group monitor type")
}
