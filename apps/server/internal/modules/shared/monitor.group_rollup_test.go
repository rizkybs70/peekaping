package shared

import "testing"

// member builds an active member with a heartbeat
func member(id, name string, status MonitorStatus) GroupChildStatus {
	return GroupChildStatus{ID: id, Name: name, Active: true, HasBeat: true, Status: status}
}

// TestGroupRollupFollowsUptimeKuma is the behaviour matrix of a group's check, as Uptime Kuma's
// group monitor type reads it (server/monitor-types/group.js): the cases here are the ones that
// source decides, including the surprising ones.
func TestGroupRollupFollowsUptimeKuma(t *testing.T) {
	tests := []struct {
		name       string
		children   []GroupChildStatus
		wantStatus MonitorStatus
		wantMsg    string
	}{
		{
			name:       "a group with no members is pending",
			children:   nil,
			wantStatus: MonitorStatusPending,
			wantMsg:    "Group empty",
		},
		{
			name:       "every member up",
			children:   []GroupChildStatus{member("a", "Api", MonitorStatusUp), member("b", "Db", MonitorStatusUp)},
			wantStatus: MonitorStatusUp,
			wantMsg:    "All children up and running",
		},
		{
			name:       "one member down takes the group down",
			children:   []GroupChildStatus{member("a", "Api", MonitorStatusUp), member("b", "Db", MonitorStatusDown)},
			wantStatus: MonitorStatusDown,
			wantMsg:    "Child monitors down: Db",
		},
		{
			name:       "a pending member keeps the group pending",
			children:   []GroupChildStatus{member("a", "Api", MonitorStatusUp), member("b", "Db", MonitorStatusPending)},
			wantStatus: MonitorStatusPending,
			wantMsg:    "Pending child monitors: Db",
		},
		{
			name:       "a member under maintenance counts as up",
			children:   []GroupChildStatus{member("a", "Api", MonitorStatusUp), member("b", "Db", MonitorStatusMaintenance)},
			wantStatus: MonitorStatusUp,
			wantMsg:    "All children up and running",
		},
		{
			name:       "maintenance does not hide a down member",
			children:   []GroupChildStatus{member("a", "Api", MonitorStatusMaintenance), member("b", "Db", MonitorStatusDown)},
			wantStatus: MonitorStatusDown,
			wantMsg:    "Child monitors down: Db",
		},
		{
			name:       "maintenance with a pending member is pending",
			children:   []GroupChildStatus{member("a", "Api", MonitorStatusMaintenance), member("b", "Db", MonitorStatusPending)},
			wantStatus: MonitorStatusPending,
			wantMsg:    "Pending child monitors: Db",
		},
		{
			name:       "down beats pending whatever the order",
			children:   []GroupChildStatus{member("a", "Api", MonitorStatusPending), member("b", "Db", MonitorStatusDown)},
			wantStatus: MonitorStatusDown,
			wantMsg:    "Child monitors down: Db; pending: Api",
		},
		{
			name:       "down after down and pending keeps both",
			children:   []GroupChildStatus{member("a", "Api", MonitorStatusPending), member("b", "Db", MonitorStatusDown), member("c", "Cache", MonitorStatusDown)},
			wantStatus: MonitorStatusDown,
			wantMsg:    "Child monitors down: Db, Cache; pending: Api",
		},
		{
			name:       "a member that has never been checked is pending",
			children:   []GroupChildStatus{{ID: "a", Name: "Api", Active: true}},
			wantStatus: MonitorStatusPending,
			wantMsg:    "Pending child monitors: Api",
		},
		{
			name:       "a member that never beat does not downgrade a down group",
			children:   []GroupChildStatus{{ID: "a", Name: "Api", Active: true}, member("b", "Db", MonitorStatusDown)},
			wantStatus: MonitorStatusDown,
			wantMsg:    "Child monitors down: Db; pending: Api",
		},
		{
			name:       "paused members are ignored, so all of them paused is up",
			children:   []GroupChildStatus{{ID: "a", Name: "Api"}, {ID: "b", Name: "Db", Status: MonitorStatusDown, HasBeat: true}},
			wantStatus: MonitorStatusUp,
			wantMsg:    "All children up and running",
		},
		{
			name:       "a nameless member is named by its id",
			children:   []GroupChildStatus{{ID: "68a1", Active: true, HasBeat: true, Status: MonitorStatusDown}},
			wantStatus: MonitorStatusDown,
			wantMsg:    "Child monitors down: #68a1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, msg := GroupRollup(tt.children)
			if status != tt.wantStatus {
				t.Errorf("status = %v, want %v", status, tt.wantStatus)
			}
			if msg != tt.wantMsg {
				t.Errorf("msg = %q, want %q", msg, tt.wantMsg)
			}
		})
	}
}

// TestGroupRollupMessageOrderFollowsTheMembers keeps the message readable the way Uptime Kuma's is:
// the members are named in the order they are read, not sorted.
func TestGroupRollupMessageOrderFollowsTheMembers(t *testing.T) {
	_, msg := GroupRollup([]GroupChildStatus{
		member("c", "Cache", MonitorStatusDown),
		member("a", "Api", MonitorStatusDown),
	})
	if msg != "Child monitors down: Cache, Api" {
		t.Errorf("msg = %q, want %q", msg, "Child monitors down: Cache, Api")
	}
}
