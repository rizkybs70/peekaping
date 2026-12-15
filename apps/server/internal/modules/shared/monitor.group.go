package shared

// MonitorTypeGroup is the type of a group monitor. A group is a monitor that is never checked: it
// has no config, no probe and no heartbeat of its own, and it is left out of the scheduler. It
// exists to hold other monitors, and its status is what its members add up to (see GroupStatusOf).
const MonitorTypeGroup = "group"

// GroupStatusOf is the status a group has, given the statuses of the members that count. A group
// counts its active members only: a paused member says nothing about the group, and a group with
// no active member is Pending, because there is nothing to judge it on.
//
// The statuses add up the way they do in Uptime Kuma, so that a group is read the same way in both:
// one member Down is enough to take the group Down, a member under maintenance makes the group
// maintenance when nothing is Down or Pending, and a member that has not been checked yet
// (Pending) keeps the group Pending until it is.
func GroupStatusOf(memberStatuses []MonitorStatus) MonitorStatus {
	up := true
	pending := false
	maintenance := false

	for _, status := range memberStatuses {
		switch status {
		case MonitorStatusDown:
			return MonitorStatusDown
		case MonitorStatusPending:
			pending = true
			up = false
		case MonitorStatusMaintenance:
			maintenance = true
			up = false
		}
	}

	switch {
	case pending:
		return MonitorStatusPending
	case maintenance:
		return MonitorStatusMaintenance
	case up && len(memberStatuses) > 0:
		return MonitorStatusUp
	default:
		// No active member: a group with nothing in it is Pending, not Up
		if len(memberStatuses) == 0 {
			return MonitorStatusPending
		}
		return MonitorStatusPending
	}
}
