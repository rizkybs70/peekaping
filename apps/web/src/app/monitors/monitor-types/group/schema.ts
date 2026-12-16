import { z } from "zod";
import { monitorBaseSchema, monitorBaseDefaultValues } from "../shared/schema";

// A group is a container: it has no target of its own, and its check reads the monitors it holds.
// It keeps the base fields (name, intervals, notifications, tags, group, location rule) so the form
// values are shaped like every other type's.
//
// It runs on no probe either: the server reads its members in its own process, so it keeps no probe
// row. The base rule asking for at least one probe would refuse the form on an install where a new
// monitor has to pick one, which is why probe_ids is widened here.
export const groupSchema = z
  .object({ type: z.literal("group") })
  .merge(monitorBaseSchema)
  .extend({ probe_ids: z.array(z.string()) });

export type GroupFormValues = z.infer<typeof groupSchema>;

export const groupDefaultValues: GroupFormValues = {
  type: "group",
  ...monitorBaseDefaultValues,
};