import { z } from "zod";
import { monitorBaseSchema, monitorBaseDefaultValues } from "../shared/schema";

// A group is a container: it has no target of its own, and its check reads the monitors it holds.
// It keeps the base fields (name, intervals, notifications, tags, group, location rule) so the form
// values are shaped like every other type's.
export const groupSchema = z.object({ type: z.literal("group") }).merge(monitorBaseSchema);

export type GroupFormValues = z.infer<typeof groupSchema>;

export const groupDefaultValues: GroupFormValues = {
  type: "group",
  ...monitorBaseDefaultValues,
};