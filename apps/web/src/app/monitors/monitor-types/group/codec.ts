import type { MonitorCreateUpdateDto, MonitorMonitorResponseDto } from "@/api";
import type { GroupFormValues } from "./schema";
import { deserializeMonitorBase, serializeMonitorBase } from "../shared/codec";

// A group stores no check config of its own: its check reads the monitors it holds, so the server
// asks for nothing more. It may belong to another group, as any monitor may, so parent_id comes from
// the form like every other type's.
export const deserialize = (data: MonitorMonitorResponseDto): GroupFormValues => ({
  type: "group",
  ...deserializeMonitorBase(data),
});

export const serialize = (values: GroupFormValues): MonitorCreateUpdateDto => ({
  type: "group",
  ...serializeMonitorBase(values),
  config: "{}",
});