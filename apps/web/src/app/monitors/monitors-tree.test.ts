import { describe, expect, it } from "vitest";
import type { MonitorMonitorResponseDto } from "@/api";
import { orderMonitorsForList, validParentGroups } from "./monitors-tree";

// Just enough of a response for the helpers: id, type, parent and a name to tell rows apart.
const monitor = (
  id: string,
  type: string,
  parent_id: string | null = null
): MonitorMonitorResponseDto => ({ id, type, name: id, parent_id } as MonitorMonitorResponseDto);

describe("validParentGroups", () => {
  const monitors = [
    monitor("group-1", "group"),
    monitor("group-member", "group", "group-1"),
    monitor("http-1", "http"),
    monitor("group-2", "group"),
  ];

  it("offers only top-level groups", () => {
    expect(validParentGroups(monitors).map((m) => m.id)).toEqual(["group-1", "group-2"]);
  });

  it("never offers the monitor being edited", () => {
    expect(validParentGroups(monitors, { excludeId: "group-2" }).map((m) => m.id)).toEqual([
      "group-1",
    ]);
  });
});

describe("orderMonitorsForList", () => {
  it("puts a group's members directly under it, indented", () => {
    const rows = orderMonitorsForList([
      monitor("group-1", "group"),
      monitor("http-1", "http"),
      monitor("member-1", "http", "group-1"),
    ]);
    expect(rows.map((row) => [row.monitor.id, row.depth])).toEqual([
      ["group-1", 0],
      ["member-1", 1],
      ["http-1", 0],
    ]);
  });

  it("keeps a member of a group that isn't loaded top-level", () => {
    const rows = orderMonitorsForList([monitor("member-1", "http", "group-1")]);
    expect(rows.map((row) => [row.monitor.id, row.depth])).toEqual([["member-1", 0]]);
  });
});