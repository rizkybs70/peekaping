import { describe, expect, it } from "vitest";
import type { MonitorMonitorResponseDto } from "@/api";
import {
  groupPathLabel,
  monitorGroupPath,
  orderMonitorsForList,
  validParentGroups,
} from "./monitors-tree";

// Just enough of a response for the helpers: id, type, parent and a name to tell rows apart.
const monitor = (
  id: string,
  type: string,
  parent_id: string | null = null,
  name = id
): MonitorMonitorResponseDto => ({ id, type, name, parent_id } as MonitorMonitorResponseDto);

describe("validParentGroups", () => {
  const monitors = [
    monitor("group-1", "group"),
    monitor("group-member", "group", "group-1"),
    monitor("http-1", "http"),
    monitor("group-2", "group"),
  ];

  it("offers every group, nested ones included", () => {
    expect(validParentGroups(monitors).map((m) => m.id)).toEqual([
      "group-1",
      "group-member",
      "group-2",
    ]);
  });

  it("never offers the monitor being edited", () => {
    expect(validParentGroups(monitors, { excludeId: "group-2" }).map((m) => m.id)).toEqual([
      "group-1",
      "group-member",
    ]);
  });

  it("never offers a group inside the monitor being edited", () => {
    expect(validParentGroups(monitors, { excludeId: "group-1" }).map((m) => m.id)).toEqual([
      "group-2",
    ]);
  });
});

describe("monitorGroupPath", () => {
  const monitors = [
    monitor("outer", "group", null, "Outer"),
    monitor("inner", "group", "outer", "Inner"),
    monitor("member", "http", "inner", "Member"),
  ];

  it("names the groups above a monitor, outermost first", () => {
    expect(monitorGroupPath(monitors, "member")).toEqual(["Outer", "Inner"]);
    expect(monitorGroupPath(monitors, "inner")).toEqual(["Outer"]);
    expect(monitorGroupPath(monitors, "outer")).toEqual([]);
  });

  it("labels a group with its path", () => {
    expect(groupPathLabel(monitors, monitors[1])).toBe("Outer / Inner");
  });

  it("stops at a cycle in the data", () => {
    const looped = [monitor("a", "group", "b", "A"), monitor("b", "group", "a", "B")];
    expect(monitorGroupPath(looped, "a")).toEqual(["B"]);
  });
});

describe("orderMonitorsForList", () => {
  const monitors = [
    monitor("group-1", "group"),
    monitor("http-1", "http"),
    monitor("member-1", "http", "group-1"),
    monitor("inner", "group", "group-1"),
    monitor("member-2", "http", "inner"),
  ];

  it("keeps a group's members folded under it by default", () => {
    const rows = orderMonitorsForList(monitors);
    expect(rows.map((row) => [row.monitor.id, row.depth])).toEqual([
      ["group-1", 0],
      ["http-1", 0],
    ]);
    expect(rows[0].childCount).toBe(2);
    expect(rows[0].expanded).toBe(false);
  });

  it("shows the members of an expanded group, one level deeper each", () => {
    const rows = orderMonitorsForList(monitors, new Set(["group-1"]));
    expect(rows.map((row) => [row.monitor.id, row.depth])).toEqual([
      ["group-1", 0],
      ["inner", 1],
      ["member-1", 1],
      ["http-1", 0],
    ]);
  });

  it("shows the members of a nested group that is expanded too", () => {
    const rows = orderMonitorsForList(monitors, new Set(["group-1", "inner"]));
    expect(rows.map((row) => [row.monitor.id, row.depth])).toEqual([
      ["group-1", 0],
      ["inner", 1],
      ["member-2", 2],
      ["member-1", 1],
      ["http-1", 0],
    ]);
  });

  it("puts a group's running members before its paused ones, then by name", () => {
    const rows = orderMonitorsForList(
      [
        monitor("group-1", "group"),
        { ...monitor("zulu", "http", "group-1"), active: false },
        { ...monitor("alpha", "http", "group-1"), active: true },
        { ...monitor("bravo", "http", "group-1"), active: true },
      ],
      new Set(["group-1"])
    );
    expect(rows.map((row) => row.monitor.id)).toEqual(["group-1", "alpha", "bravo", "zulu"]);
  });

  it("keeps a member of a group that isn't loaded top-level", () => {
    const rows = orderMonitorsForList([monitor("member-1", "http", "group-1")]);
    expect(rows.map((row) => [row.monitor.id, row.depth])).toEqual([["member-1", 0]]);
  });

  it("shows a group that holds itself once, not twice", () => {
    const rows = orderMonitorsForList(
      [monitor("group-1", "group", "group-1")],
      new Set(["group-1"])
    );
    expect(rows.map((row) => [row.monitor.id, row.depth])).toEqual([["group-1", 0]]);
  });

  it("puts the groups above the standalone monitors, whatever the API sent first", () => {
    const rows = orderMonitorsForList([
      monitor("aaa-standalone", "http", null, "aaa standalone"),
      monitor("zzz-group", "group", null, "zzz group"),
    ]);
    expect(rows.map((row) => row.monitor.id)).toEqual(["zzz-group", "aaa-standalone"]);
  });

  it("puts a nested group above the monitors beside it in its parent", () => {
    const rows = orderMonitorsForList(
      [
        monitor("outer", "group", null, "Outer"),
        monitor("aaa-member", "http", "outer", "aaa member"),
        monitor("zzz-inner", "group", "outer", "zzz inner"),
      ],
      new Set(["outer"])
    );
    expect(rows.map((row) => [row.monitor.id, row.depth])).toEqual([
      ["outer", 0],
      ["zzz-inner", 1],
      ["aaa-member", 1],
    ]);
  });

  it("keeps the groups first even when a group is paused and a monitor is running", () => {
    const rows = orderMonitorsForList([
      { ...monitor("standalone", "http", null, "aaa running"), active: true },
      { ...monitor("paused-group", "group", null, "zzz paused group"), active: false },
    ]);
    expect(rows.map((row) => row.monitor.id)).toEqual(["paused-group", "standalone"]);
  });

  it("draws the same order however the monitors are sent", () => {
    const tree = [
      monitor("group-1", "group", null, "Group"),
      monitor("standalone", "http", null, "Standalone"),
      monitor("inner", "group", "group-1", "Inner"),
      monitor("member", "http", "group-1", "Member"),
    ];
    const expanded = new Set(["group-1", "inner"]);
    const draw = (monitors: MonitorMonitorResponseDto[]) =>
      orderMonitorsForList(monitors, expanded).map((row) => [row.monitor.id, row.depth]);
    expect(draw([...tree].reverse())).toEqual(draw(tree));
    expect(draw(tree)).toEqual([
      ["group-1", 0],
      ["inner", 1],
      ["member", 1],
      ["standalone", 0],
    ]);
  });
});