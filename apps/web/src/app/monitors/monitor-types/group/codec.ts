import type { MonitorCreateUpdateDto, MonitorMonitorResponseDto } from "@/api";
import type { GroupFormValues } from "./schema";
import { deserializeMonitorBase, serializeMonitorBase } from "../shared/codec";

// A group stores no check config and never has a parent of its own (the server refuses one), so
// its codec sends an empty config and forces parent_id back to null whatever the form holds.
export const deserialize = (data: MonitorMonitorResponseDto): GroupFormValues => ({
  type: "group",
  ...deserializeMonitorBase(data),
});

export const serialize = (values: GroupFormValues): MonitorCreateUpdateDto => ({
  type: "group",
  ...serializeMonitorBase(values),
  parent_id: null,
  config: "{}",
});