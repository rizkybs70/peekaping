import type { MonitorMonitorResponseDto } from "@/api";

// How far each level of a nested group is indented, in pixels: Uptime Kuma's 20px per level
export const MONITOR_INDENT_PX = 20;

const idOf = (monitor: MonitorMonitorResponseDto): string => monitor.id ?? "";

// The members of each monitor, by its id: the monitors that belong to it
const membersByParent = (
  monitors: MonitorMonitorResponseDto[]
): Map<string, MonitorMonitorResponseDto[]> => {
  const members = new Map<string, MonitorMonitorResponseDto[]>();
  for (const monitor of monitors) {
    const parent = monitor.parent_id;
    if (!parent || parent === monitor.id) continue;
    const siblings = members.get(parent) ?? [];
    siblings.push(monitor);
    members.set(parent, siblings);
  }
  return members;
};

// Every monitor inside the given one, however deep: the members of its members and so on
const descendantIds = (monitors: MonitorMonitorResponseDto[], id: string): Set<string> => {
  const members = membersByParent(monitors);
  const found = new Set<string>();
  const queue = [id];
  while (queue.length > 0) {
    const current = queue.shift() as string;
    for (const member of members.get(current) ?? []) {
      const memberId = idOf(member);
      // A cycle that had slipped into the data ends the walk rather than looping
      if (!memberId || found.has(memberId)) continue;
      found.add(memberId);
      queue.push(memberId);
    }
  }
  return found;
};

// The groups a monitor may name as its parent: every group of the workspace except the monitor
// itself and the groups it already holds, which would leave the two of them in a loop of parents.
// Groups nest, as in Uptime Kuma, and the server refuses anything else, so the select offers only
// these.
export const validParentGroups = (
  monitors: MonitorMonitorResponseDto[],
  { excludeId }: { excludeId?: string } = {}
): MonitorMonitorResponseDto[] => {
  const inside = excludeId ? descendantIds(monitors, excludeId) : new Set<string>();
  return monitors.filter(
    (monitor) =>
      monitor.type === "group" && idOf(monitor) !== excludeId && !inside.has(idOf(monitor))
  );
};

// The names of the groups above a monitor, outermost first, for the parent select and the
// breadcrumb. A cycle in the data ends the walk rather than looping.
export const monitorGroupPath = (monitors: MonitorMonitorResponseDto[], id: string): string[] => {
  const byId = new Map(monitors.map((monitor) => [idOf(monitor), monitor]));
  const path: string[] = [];
  const seen = new Set<string>([id]);
  let parent = byId.get(id)?.parent_id ?? null;
  while (parent && !seen.has(parent)) {
    seen.add(parent);
    const group = byId.get(parent);
    if (!group) break;
    path.unshift(group.name ?? parent);
    parent = group.parent_id ?? null;
  }
  return path;
};

// The group's own name with the groups above it, for a select that lists every group flat
export const groupPathLabel = (
  monitors: MonitorMonitorResponseDto[],
  group: MonitorMonitorResponseDto
): string => [...monitorGroupPath(monitors, idOf(group)), group.name ?? idOf(group)].join(" / ");

// The order monitors are listed in at one level, whatever order the API sent them in: a group
// first, so that each group and everything it holds sit together above the standalone monitors,
// then the ones that are running, then by name. Uptime Kuma sorts on active, then on weight
// (highest first, and every monitor it creates gets 2000), then on name, so it has no group-first
// rule of its own and this model has no weight column: the type is the first key here, on purpose,
// and the name keeps the order the same between loads.
const listOrder = (a: MonitorMonitorResponseDto, b: MonitorMonitorResponseDto): number => {
  const groupA = a.type === "group" ? 0 : 1;
  const groupB = b.type === "group" ? 0 : 1;
  if (groupA !== groupB) return groupA - groupB;
  const activeA = a.active === false ? 1 : 0;
  const activeB = b.active === false ? 1 : 0;
  if (activeA !== activeB) return activeA - activeB;
  return (a.name ?? "").localeCompare(b.name ?? "");
};

// A level's monitors in that order, without touching the array that was given
export const inListOrder = (
  monitors: MonitorMonitorResponseDto[]
): MonitorMonitorResponseDto[] => [...monitors].sort(listOrder);

export interface MonitorListRow {
  monitor: MonitorMonitorResponseDto;
  // 0 for a top-level monitor, and one more for each group above it
  depth: number;
  // How many monitors sit directly in the group: none for a monitor that holds nothing
  childCount: number;
  // True when the group's members are shown: a group starts folded, as in Uptime Kuma
  expanded: boolean;
}

// The monitors list as a tree: a group's members directly under it, indented one level each, and
// only when the group is expanded (a group with members starts folded). Each level is ordered by
// inListOrder, so the groups come before the standalone monitors and the order is the same however
// the API sent the monitors. A member whose group isn't in the loaded pages, or doesn't belong to
// one, stays top-level so that it never disappears from the list. A cycle in the data is shown
// once, not followed.
export const orderMonitorsForList = (
  monitors: MonitorMonitorResponseDto[],
  expanded: ReadonlySet<string> = new Set()
): MonitorListRow[] => {
  const present = new Set(monitors.map(idOf).filter(Boolean));
  const members = membersByParent(monitors);
  const topLevel: MonitorMonitorResponseDto[] = [];

  for (const monitor of monitors) {
    const parent = monitor.parent_id;
    if (parent && parent !== monitor.id && present.has(parent)) continue;
    topLevel.push(monitor);
  }

  const rows: MonitorListRow[] = [];
  const seen = new Set<string>();
  const walk = (monitor: MonitorMonitorResponseDto, depth: number): void => {
    const id = idOf(monitor);
    if (seen.has(id)) return;
    seen.add(id);
    const children = inListOrder(members.get(id) ?? []);
    const open = expanded.has(id);
    rows.push({ monitor, depth, childCount: children.length, expanded: open });
    if (!open) return;
    for (const child of children) walk(child, depth + 1);
  };

  for (const monitor of inListOrder(topLevel)) walk(monitor, 0);
  return rows;
};