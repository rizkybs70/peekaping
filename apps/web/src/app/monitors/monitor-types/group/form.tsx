import { TypographyH4 } from "@/components/ui/typography";
import { Card, CardContent } from "@/components/ui/card";
import General from "../shared/general";
import { useLocalizedTranslation } from "@/hooks/useTranslation";

// A group is only a container: it has no target and no check settings, so its form shows the
// general fields (name and type) and says what a group is. Its members pick it as their parent.
const GroupForm = () => {
  const { t } = useLocalizedTranslation();

  return (
    <Card>
      <CardContent className="space-y-4">
        <General />
        <TypographyH4>{t("monitors.form.group.title")}</TypographyH4>
        <p className="text-sm text-muted-foreground">{t("monitors.form.group.description")}</p>
      </CardContent>
    </Card>
  );
};

export default GroupForm;