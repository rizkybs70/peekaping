import type { MonitorMonitorResponseDto } from "@/api";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent } from "@/components/ui/card";
import { useNavigate } from "react-router-dom";
import { AlertTriangle, ChevronDown, ChevronRight, Pause } from "lucide-react";
import BarHistory from "@/components/bars";
import { useQuery } from "@tanstack/react-query";
import { useMemo } from "react";
import { getMonitorsByIdHeartbeatsOptions } from "@/api/@tanstack/react-query.gen";
import { useLocalizedTranslation } from "@/hooks/useTranslation";
import { cn } from "@/lib/utils";
import StaleMarker from "./stale-marker";
import { getMonitorStatusView } from "./monitor-status";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { monitorTypeDisabledReason } from "../monitor-types/disabled";
import { formatMonitorTarget } from "../monitor-types/registry";
import { parseMonitorConfig } from "../monitor-types/monitor-target";
import { MONITOR_INDENT_PX } from "../monitors-tree";

interface MonitorCardProps {
  monitor: MonitorMonitorResponseDto;
  // 0 for a top-level monitor, one more for each group above it
  depth?: number;
  // How many monitors sit directly in the group: none for a monitor that holds nothing
  childCount?: number;
  // True when the group's members are shown
  expanded?: boolean;
  // Folds or unfolds the group's members
  onToggleGroup?: (id: string) => void;
  // The names of the probes the monitor runs on. Left out when the install has no remote probe.
  probes?: { id: string; name: string }[];
  // The ids of those probes that don't run the monitor's type, so that none of them checks it
  unsupportedProbeIds?: string[];
}

const MonitorCard = ({
  monitor,
  depth = 0,
  childCount = 0,
  expanded = false,
  onToggleGroup,
  probes,
  unsupportedProbeIds,
}: MonitorCardProps) => {
  const navigate = useNavigate();
  const workspacePath = useWorkspacePath();
  const { t } = useLocalizedTranslation();
  // The install turned the monitor's type off: it shows as paused whatever its own setting is,
  // since nothing checks it, and says why
  const typeDisabled = monitor.type_disabled === true;
  // So does a monitor past its workspace's limit of active monitors, which nothing checks either
  const overLimit = monitor.over_limit === true;
  const paused = monitor.active === false || typeDisabled || overLimit;
  // A group is checked like any other monitor: its own check reads the monitors it holds, so it has
  // heartbeats of its own, and this row shows them (as in Uptime Kuma, where a group's uptime is
  // the uptime of its own checks)
  const isGroup = monitor.type === "group";
  // What the monitor checks, as its page header shows it, so monitors of one type can be told apart
  const target = useMemo(
    () => formatMonitorTarget(monitor.type, parseMonitorConfig(monitor.config)),
    [monitor.type, monitor.config]
  );

  const { data: heartbeats } = useQuery({
    ...getMonitorsByIdHeartbeatsOptions({
      path: {
        id: monitor.id!,
      },
      query: {
        limit: 50,
        reverse: true,
      },
    }),
    enabled: !!monitor.id,
  });

  return (
    <Card
      key={monitor.id}
      className={cn(
        "mb-2 p-2 hover:cursor-pointer light:hover:bg-gray-100 dark:hover:bg-zinc-800",
        depth > 0 && "border-l-2 border-l-muted"
      )}
      style={depth > 0 ? { marginLeft: depth * MONITOR_INDENT_PX } : undefined}
      onClick={() => navigate(workspacePath(`/monitors/${monitor.id}`))}
      data-testid="monitor-card"
      data-depth={depth}
    >
      <CardContent className="px-2">
        <div className="flex justify-between flex-col md:flex-row">
          <div className="flex items-center mb-4 md:mb-0 md:flex-1">
            {isGroup && childCount > 0 ? (
              <button
                type="button"
                className="mr-2 shrink-0 cursor-pointer rounded p-1 text-muted-foreground hover:bg-muted"
                aria-expanded={expanded}
                data-testid="monitor-group-toggle"
                title={
                  expanded ? t("monitors.card.group_collapse") : t("monitors.card.group_expand")
                }
                onClick={(event) => {
                  // The card itself opens the monitor; folding stays on the list
                  event.stopPropagation();
                  onToggleGroup?.(monitor.id!);
                }}
              >
                {expanded ? (
                  <ChevronDown className="w-4 h-4" aria-hidden />
                ) : (
                  <ChevronRight className="w-4 h-4" aria-hidden />
                )}
              </button>
            ) : null}
            <div className="text-sm text-gray-500 mr-4 min-w-[60px] shrink-0">
              {(() => {
                if (paused) {
                  return (
                    <span className="flex items-center text-yellow-500 font-semibold">
                      <Pause className="w-5 h-5 mr-1" />{" "}
                      {t("monitors.view.status.paused")}
                    </span>
                  );
                }
                const lastHeartbeat =
                  heartbeats?.data?.[heartbeats.data.length - 1];
                const statusView = getMonitorStatusView(
                  lastHeartbeat?.status ?? (isGroup ? monitor.status : undefined)
                );
                if (!statusView) return null;
                const StatusIcon = statusView.icon;
                return (
                  <span
                    className={cn(
                      "flex items-center font-semibold",
                      statusView.cardColor
                    )}
                  >
                    <StatusIcon className="w-5 h-5 mr-1" />{" "}
                    {statusView.name(t)}
                  </span>
                );
              })()}
            </div>

            <div className="flex flex-col flex-1 min-w-[100px]">
              <h3 className="font-bold mb-1">{monitor.name}</h3>
              {/* Plain text, not a link: a click anywhere on the card opens the monitor.
                  contain-inline-size keeps a long target from widening the card, so it is cut short instead */}
              {target && (
                <p
                  className="text-xs text-muted-foreground mb-1 truncate contain-inline-size"
                  title={target.label}
                  data-testid="monitor-target"
                >
                  {target.label}
                </p>
              )}
              {isGroup && (
                <p
                  className="text-xs text-muted-foreground mb-1"
                  data-testid="monitor-group-members"
                >
                  {t("monitors.card.group_members", { count: childCount })}
                </p>
              )}
              {typeDisabled && (
                <p className="text-xs text-amber-500 mb-1" data-testid="monitor-type-disabled">
                  {monitorTypeDisabledReason(t, monitor.type ?? "")}
                </p>
              )}
              {overLimit && (
                <p className="text-xs text-amber-500 mb-1" data-testid="monitor-over-limit">
                  {t("monitors.over_limit")}
                </p>
              )}
              <div className="flex flex-wrap gap-1">
                <Badge variant={"outline"}>{monitor.type}</Badge>
                {probes?.map(({ id, name }) => {
                  const unsupported = !!unsupportedProbeIds?.includes(id);
                  const unsupportedText = t("probes.monitor_probe_unsupported", { name, type: monitor.type });
                  return (
                    <Badge
                      key={id}
                      variant={"outline"}
                      className={cn(unsupported && "border-amber-500 text-amber-500")}
                      title={unsupported ? unsupportedText : t("probes.monitor_probe", { name })}
                      data-testid="monitor-probe-badge"
                      data-unsupported={unsupported || undefined}
                    >
                      {unsupported && <AlertTriangle className="w-3 h-3" aria-hidden />}
                      {name}
                      {/* The tooltip needs a pointer: screen readers, and keyboard users on the card's link, read this */}
                      {unsupported && <span className="sr-only">{unsupportedText}</span>}
                    </Badge>
                  );
                })}
              </div>
            </div>
          </div>

          <div className="flex flex-col w-full md:w-[400px] justify-center mb-2 md:mb-0">
            <div className="text-sm text-gray-500 mb-1">
              {t("monitors.card.check_interval")} {monitor.interval}s
            </div>
            {!paused && (
              <StaleMarker
                className="mb-1"
                staleSince={monitor.stale_since}
                lastHeartbeatTime={
                  heartbeats?.data?.[heartbeats.data.length - 1]?.time
                }
              />
            )}

            <BarHistory
              segmentWidth={6}
              gap={2}
              barHeight={16}
              borderRadius={2}
              data={heartbeats?.data || []}
              tooltip={false}
            />
          </div>
        </div>
      </CardContent>
    </Card>
  );
};

export default MonitorCard;