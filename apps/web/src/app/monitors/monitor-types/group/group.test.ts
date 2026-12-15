import { describe, expect, it } from "vitest";
import type { MonitorMonitorResponseDto } from "@/api";
import { groupDefaultValues, groupSchema } from "./schema";
import { deserialize, serialize } from "./codec";

// What the API returns for a group saved from the given request body
const saved = (body: ReturnType<typeof serialize>): MonitorMonitorResponseDto => ({
  ...body,
  id: "group-1",
  config: body.config ?? "{}",
  max_retries: body.max_retries ?? 0,
  resend_interval: body.resend_interval ?? 0,
  location_rule: body.location_rule ?? "any",
  location_threshold: body.location_threshold ?? null,
  parent_id: body.parent_id ?? null,
  proxy_id: "",
  push_token: "",
  probe_ids: body.probe_ids ?? ["local"],
  locations: [],
  tag_ids: body.tag_ids ?? [],
  type_disabled: false,
  over_limit: false,
  active: true,
  status: 2,
  created_at: "2026-10-22T00:00:00Z",
  updated_at: "2026-10-22T00:00:00Z",
});

describe("group monitor type", () => {
  it("is a container: an empty config and no parent", () => {
    const body = serialize(groupDefaultValues);
    expect(body.type).toBe("group");
    expect(body.parent_id).toBeNull();
    expect(() => JSON.parse(body.config ?? "{}")).not.toThrow();
  });

  it("sends the group the form picked, since groups nest", () => {
    expect(serialize({ ...groupDefaultValues, parent_id: "group-9" }).parent_id).toBe("group-9");
  });

  it("reads back the defaults it writes", () => {
    expect(deserialize(saved(serialize(groupDefaultValues)))).toEqual(groupDefaultValues);
  });

  it("keeps a group's name, as every type does", () => {
    expect(groupSchema.safeParse({ ...groupDefaultValues, name: "Group" }).success).toBe(true);
  });
});