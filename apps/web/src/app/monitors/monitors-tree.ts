import type { MonitorMonitorResponseDto } from "@/api";

// The groups a monitor may name as its parent: a monitor of type group, with no parent of its own
// (groups don't nest), and never the monitor being edited. The server refuses anything else, so
// the select offers only these.
export const validParentGroups = (
  monitors: MonitorMonitorResponseDto[],
  { excludeId }: { excludeId?: string } = {}
): MonitorMonitorResponseDto[] =>
  monitors.filter(
    (monitor) => monitor.type === "group" && !monitor.parent_id && monitor.id !== excludeId
  );

export interface MonitorListRow {
  monitor: MonitorMonitorResponseDto;
  // 0 for a top-level monitor, 1 for a member shown under its group
  depth: number;
}

// The monitors list with each group's members directly under it, indented one level. A member
// whose group isn't in the loaded pages, or doesn't belong to one, stays top-level, so a member
// never disappears from the list. The load order is kept within each level.
export const orderMonitorsForList = (
  monitors: MonitorMonitorResponseDto[]
): MonitorListRow[] => {
  const present = new Set(monitors.map((monitor) => monitor.id).filter(Boolean));
  const membersOf = new Map<string, MonitorMonitorResponseDto[]>();
  const topLevel: MonitorMonitorResponseDto[] = [];

  for (const monitor of monitors) {
    const parent = monitor.parent_id;
    if (parent && parent !== monitor.id && present.has(parent)) {
      const members = membersOf.get(parent) ?? [];
      members.push(monitor);
      membersOf.set(parent, members);
    } else {
      topLevel.push(monitor);
    }
  }

  const rows: MonitorListRow[] = [];
  for (const monitor of topLevel) {
    rows.push({ monitor, depth: 0 });
    for (const member of membersOf.get(monitor.id!) ?? []) {
      rows.push({ monitor: member, depth: 1 });
    }
  }
  return rows;
};