package shared_test

import (
	"testing"

	"peekaping/internal/modules/shared"

	"github.com/stretchr/testify/assert"
)

// GroupStatusOf is the status a group monitor has, given the statuses of its active members. It
// adds them up the way Uptime Kuma reads a group: one member Down is enough, a member under
// maintenance makes the group maintenance when nothing is Down or Pending, and a member that has
// not been checked yet keeps the group Pending. A group with no member has nothing to judge it on,
// so it stays Pending.
func TestGroupStatusOf(t *testing.T) {
	up, down, pending, maintenance := shared.MonitorStatusUp, shared.MonitorStatusDown, shared.MonitorStatusPending, shared.MonitorStatusMaintenance

	for _, tc := range []struct {
		name    string
		members []shared.MonitorStatus
		want    shared.MonitorStatus
	}{
		{"a group with no members is Pending", nil, pending},
		{"a group whose members are all Up is Up", []shared.MonitorStatus{up, up}, up},
		{"one Down member among Ups takes the group Down", []shared.MonitorStatus{up, down, up}, down},
		{"a Pending member keeps the group Pending", []shared.MonitorStatus{up, pending}, pending},
		{"a member under maintenance makes the group maintenance when all are Up or maintenance", []shared.MonitorStatus{up, maintenance, maintenance}, maintenance},
		{"Pending beats maintenance", []shared.MonitorStatus{maintenance, pending}, pending},
		{"Down beats maintenance", []shared.MonitorStatus{maintenance, down}, down},
		{"Down beats everything", []shared.MonitorStatus{up, pending, maintenance, down}, down},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, shared.GroupStatusOf(tc.members))
		})
	}
}
