package shared

import "strings"

// MonitorTypeGroup is the type of a group monitor. A group is a monitor whose check reads the last
// heartbeats of the monitors that belong to it: it runs on its own interval like any other monitor
// and stores its own heartbeats. Its status is what its members add up to (see GroupRollup), read
// the way Uptime Kuma reads a group.
const MonitorTypeGroup = "group"

// GroupChildStatus is one member of a group as the rollup reads it: the monitor's id and name,
// whether it is active, and the status of its last heartbeat. A member that has never been checked
// has no heartbeat, which HasBeat reports.
type GroupChildStatus struct {
	ID      string
	Name    string
	Active  bool
	HasBeat bool
	Status  MonitorStatus
}

// GroupRollup is the status and the message a group's check reports, given its members. It follows
// Uptime Kuma's group check (server/monitor-types/group.js) exactly:
//
//   - A group with no members at all is Pending, "Group empty".
//   - A paused member says nothing about the group: it is skipped. A group whose members are all
//     paused is Up, "All children up and running", not Pending.
//   - Of the members that count, only Down and Pending are read: a member under Maintenance counts
//     as up, so a group is never Pending or Down because of a maintenance window of one of its
//     members.
//   - Down beats Pending and Up; Pending beats Up; Up is where a group starts.
//   - The message names the members that are down, and the ones that are pending, in the order they
//     are given. A member with no name is named by its id, as "#<id>".
func GroupRollup(children []GroupChildStatus) (MonitorStatus, string) {
	if len(children) == 0 {
		return MonitorStatusPending, "Group empty"
	}

	rollup := groupRollup{worst: MonitorStatusUp}
	for _, child := range children {
		rollup.add(child)
	}
	return rollup.result()
}

// groupRollup folds a group's members into the status and the message the group's check reports.
type groupRollup struct {
	worst   MonitorStatus
	down    []string
	pending []string
}

// add folds one member in: a paused member says nothing about the group, a member that has never been
// checked keeps the group Pending unless something is already Down, and Down beats Pending.
func (r *groupRollup) add(child GroupChildStatus) {
	if !child.Active {
		return
	}

	if !child.HasBeat {
		r.raisePending()
		r.pending = append(r.pending, child.label())
		return
	}

	switch child.Status {
	case MonitorStatusDown:
		r.worst = MonitorStatusDown
		r.down = append(r.down, child.label())
	case MonitorStatusPending:
		r.raisePending()
		r.pending = append(r.pending, child.label())
	}
}

// raisePending moves the group to Pending unless a member has already made it Down: Down beats
// Pending beats Up.
func (r *groupRollup) raisePending() {
	if r.worst == MonitorStatusUp {
		r.worst = MonitorStatusPending
	}
}

// result is the status and the message of the members folded in so far.
func (r *groupRollup) result() (MonitorStatus, string) {
	switch r.worst {
	case MonitorStatusUp:
		return MonitorStatusUp, "All children up and running"
	case MonitorStatusPending:
		return MonitorStatusPending, "Pending child monitors: " + strings.Join(r.pending, ", ")
	}

	message := "Child monitors down: " + strings.Join(r.down, ", ")
	if len(r.pending) > 0 {
		message += "; pending: " + strings.Join(r.pending, ", ")
	}
	return MonitorStatusDown, message
}

// label is how a member is named in the message: its name, or its id when it has none.
func (c GroupChildStatus) label() string {
	if c.Name == "" {
		return "#" + c.ID
	}
	return c.Name
}
