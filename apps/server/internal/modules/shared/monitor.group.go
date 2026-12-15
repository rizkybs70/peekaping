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

	worst := MonitorStatusUp
	var down, pending []string

	for _, child := range children {
		if !child.Active {
			// Ignore inactive (=paused) children
			continue
		}

		label := child.Name
		if label == "" {
			label = "#" + child.ID
		}

		if !child.HasBeat {
			// A member that has never been checked keeps the group Pending, unless something is
			// already Down
			if worst == MonitorStatusUp {
				worst = MonitorStatusPending
			}
			pending = append(pending, label)
			continue
		}

		switch child.Status {
		case MonitorStatusDown:
			worst = MonitorStatusDown
			down = append(down, label)
		case MonitorStatusPending:
			if worst != MonitorStatusDown {
				worst = MonitorStatusPending
			}
			pending = append(pending, label)
		}
	}

	switch worst {
	case MonitorStatusUp:
		return MonitorStatusUp, "All children up and running"
	case MonitorStatusPending:
		return MonitorStatusPending, "Pending child monitors: " + strings.Join(pending, ", ")
	}

	message := "Child monitors down: " + strings.Join(down, ", ")
	if len(pending) > 0 {
		message += "; pending: " + strings.Join(pending, ", ")
	}
	return MonitorStatusDown, message
}
