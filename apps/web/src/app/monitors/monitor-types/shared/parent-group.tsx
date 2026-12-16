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
import { groupPathLabel, validParentGroups } from "../../monitors-tree";

// The value the select holds for "no group", since a Select item's value can't be null
const NO_PARENT = "none";

// The monitor's group: a clearable select of the workspace's groups, each labelled with the groups
// above it. Groups nest, as in Uptime Kuma, so a group's own form shows it too (a group may be made
// inside another), and the select leaves out the monitor itself and the groups it holds: either
// would leave the two of them in a loop of parents, which the server refuses as well. It is hidden
// when there is no group to pick: the Type select's "Group" is how a group gets made first.
const ParentGroup = () => {
  const { form, monitor } = useMonitorFormContext();
  const { t } = useLocalizedTranslation();

  // The list the whole app shares; a workspace's first 100 monitors hold its groups in practice.
  const { data } = useQuery(getMonitorsOptions({ query: { limit: 100 } }));
  const all = data?.data ?? [];
  const groups = validParentGroups(all, { excludeId: monitor?.data?.id });

  if (groups.length === 0) return null;

  return (
    <FormField
      control={form.control}
      name="parent_id"
      render={({ field }) => (
        <FormItem>
          <FormLabel>{t("monitors.form.shared.parent.label")}</FormLabel>
          {/* FormControl wraps SelectTrigger, not Select: the label's htmlFor reaches the trigger's id
              only then, and the select keeps a name a test or a screen reader can find it by */}
          <Select
            value={field.value ?? NO_PARENT}
            onValueChange={(value) => field.onChange(value === NO_PARENT ? null : value)}
          >
            <FormControl>
              <SelectTrigger>
                <SelectValue placeholder={t("monitors.form.shared.parent.placeholder")} />
              </SelectTrigger>
            </FormControl>
            <SelectContent>
              <SelectItem value={NO_PARENT}>{t("monitors.form.shared.parent.none")}</SelectItem>
              {groups.map((group) => (
                <SelectItem key={group.id} value={group.id!}>
                  {groupPathLabel(all, group)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <FormDescription>{t("monitors.form.shared.parent.description")}</FormDescription>
          <FormMessage />
        </FormItem>
      )}
    />
  );
};

export default ParentGroup;