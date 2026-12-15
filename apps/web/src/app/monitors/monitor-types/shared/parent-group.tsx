import { useQuery } from "@tanstack/react-query";
import { getMonitorsOptions } from "@/api/@tanstack/react-query.gen";
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from "@/components/ui/form";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useLocalizedTranslation } from "@/hooks/useTranslation";
import { useMonitorFormContext } from "../../context/monitor-form-context";
import { validParentGroups } from "../../monitors-tree";

// The value the select holds for "no group", since a Select item's value can't be null
const NO_PARENT = "none";

// The monitor's group: a clearable select of the workspace's top-level groups. A group is never a
// member, so a group's own form doesn't show it, and it is hidden when the workspace has no group:
// there is nothing to pick, and the Type select's "Group" is how a group gets made first.
const ParentGroup = () => {
  const { form, monitor } = useMonitorFormContext();
  const { t } = useLocalizedTranslation();
  const type = form.watch("type");

  // The list the whole app shares; a workspace's first 100 monitors hold its groups in practice.
  // A group's own form has no parent to pick, so it doesn't ask.
  const { data } = useQuery({
    ...getMonitorsOptions({ query: { limit: 100 } }),
    enabled: type !== "group",
  });
  const groups = validParentGroups(data?.data ?? [], { excludeId: monitor?.data?.id });

  if (type === "group" || groups.length === 0) return null;

  return (
    <FormField
      control={form.control}
      name="parent_id"
      render={({ field }) => (
        <FormItem>
          <FormLabel>{t("monitors.form.shared.parent.label")}</FormLabel>
          <FormControl>
            <Select
              value={field.value ?? NO_PARENT}
              onValueChange={(value) => field.onChange(value === NO_PARENT ? null : value)}
            >
              <SelectTrigger>
                <SelectValue placeholder={t("monitors.form.shared.parent.placeholder")} />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NO_PARENT}>{t("monitors.form.shared.parent.none")}</SelectItem>
                {groups.map((group) => (
                  <SelectItem key={group.id} value={group.id!}>
                    {group.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </FormControl>
          <FormDescription>{t("monitors.form.shared.parent.description")}</FormDescription>
          <FormMessage />
        </FormItem>
      )}
    />
  );
};

export default ParentGroup;