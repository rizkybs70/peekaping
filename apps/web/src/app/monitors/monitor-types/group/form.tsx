import { TypographyH4 } from "@/components/ui/typography";
import { Card, CardContent } from "@/components/ui/card";
import General from "../shared/general";
import Notifications from "../shared/notifications";
import { useMonitorFormContext } from "../../context/monitor-form-context";
import { useLocalizedTranslation } from "@/hooks/useTranslation";

// A group is only a container: it has no target and no check settings, so its form shows the
// general fields (name and type), says what a group is, and lists the channels its own heartbeat
// notifies on. Its members pick it as their parent.
//
// A group's channels are its own on both sides: nothing is inherited from the monitors it holds (a
// member's channel never notifies for the group) and nothing is handed down (ticking a channel here
// does not notify for its members). The picker is the component every other type uses.
const GroupForm = () => {
  const { t } = useLocalizedTranslation();
  const { setNotifierSheetOpen } = useMonitorFormContext();

  return (
    <>
      <Card>
        <CardContent className="space-y-4">
          <General />
          <TypographyH4>{t("monitors.form.group.title")}</TypographyH4>
          <p className="text-sm text-muted-foreground">{t("monitors.form.group.description")}</p>
        </CardContent>
      </Card>

      <Card>
        <CardContent className="space-y-4">
          <Notifications onNewNotifier={() => setNotifierSheetOpen(true)} />
        </CardContent>
      </Card>
    </>
  );
};

export default GroupForm;