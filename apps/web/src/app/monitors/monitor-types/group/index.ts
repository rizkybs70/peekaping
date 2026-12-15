import { defineMonitorType } from "../definition";
import { groupSchema, groupDefaultValues } from "./schema";
import { deserialize, serialize } from "./codec";
import GroupForm from "./form";

export const groupMonitorType = defineMonitorType({
  type: "group",
  labelKey: "monitors.form.type.group",
  schema: groupSchema,
  defaultValues: groupDefaultValues,
  deserialize,
  serialize,
  Form: GroupForm,
});