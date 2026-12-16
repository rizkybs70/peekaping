import { describe, expect, it, vi } from "vitest";
import { FormProvider, useForm } from "react-hook-form";
import type { QueryClient } from "@tanstack/react-query";
import type { NotificationChannelModel } from "@/api/types.gen";
import { renderAs, text } from "@/test-support/render-with-me";
import { allNotificationChannelsOptions } from "../shared/channel-support";
import GroupForm from "./form";

const { opened } = vi.hoisted(() => ({ opened: vi.fn() }));

// The form is rendered on its own, so the context hands back the form it is inside (the real one
// keeps the same instance in React state) and the notifier sheet is a spy
vi.mock("../../context/monitor-form-context", async () => {
  const { useFormContext } = await import("react-hook-form");
  return {
    useMonitorFormContext: () => ({
      form: useFormContext(),
      notifierSheetOpen: false,
      setNotifierSheetOpen: opened,
    }),
  };
});

// Static markup runs no effects: the channel list is seeded, never fetched
vi.mock("@/api/sdk.gen", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/sdk.gen")>()),
  getNotificationChannels: vi.fn(() => new Promise(() => {})),
}));

const channel = (n: number, extra: Partial<NotificationChannelModel> = {}): NotificationChannelModel => ({
  id: `c${n}`,
  name: `Channel ${n}`,
  type: "telegram",
  config: null,
  active: true,
  is_default: false,
  created_at: "2026-10-28T00:00:00Z",
  updated_at: "2026-10-28T00:00:00Z",
  ...extra,
});

// The group form as the create and the edit page render it: both mount the type's own form inside
// the shared form, which is what carries notification_ids
const Group = ({ ids }: { ids: string[] }) => {
  const form = useForm({ defaultValues: { notification_ids: ids } });
  return (
    <FormProvider {...form}>
      <GroupForm />
    </FormProvider>
  );
};

const rendered = (seed: (client: QueryClient) => void, ids: string[] = []) =>
  renderAs({ instanceAdmin: false, role: "admin" }, <Group ids={ids} />, undefined, seed);

const loaded = (channels: NotificationChannelModel[]) => (client: QueryClient) =>
  client.setQueryData(allNotificationChannelsOptions().queryKey, { message: "success", data: channels });

const ADD = text("monitors.form.shared.notifications.add_notifier");

describe("The group monitor form's notification picker", () => {
  it("offers the picker, with the channels the group already has ticked", () => {
    const html = rendered(loaded([channel(1), channel(2)]), ["c1"]);
    expect(html).toContain(ADD);
    expect(html).toContain('aria-label="Remove Channel 1"');
    expect(html).not.toContain('aria-label="Remove Channel 2"');
  });

  it("keeps a group on several channels", () => {
    const html = rendered(loaded([channel(1), channel(2), channel(3)]), ["c1", "c3"]);
    expect(html).toContain('aria-label="Remove Channel 1"');
    expect(html).toContain('aria-label="Remove Channel 3"');
    expect(html).not.toContain('aria-label="Remove Channel 2"');
  });

  it("shows no tick for a group that has none, and still offers the picker", () => {
    const html = rendered(loaded([channel(1), channel(2)]), []);
    expect(html).toContain(ADD);
    expect(html).not.toContain('aria-label="Remove ');
  });

  it("a switched off channel that is ticked stays ticked, as on every other type", () => {
    const html = rendered(loaded([channel(1, { active: false })]), ["c1"]);
    expect(html).toContain('aria-label="Remove Channel 1"');
  });

  it("still says what a group is", () => {
    const html = rendered(loaded([]), []);
    expect(html).toContain(text("monitors.form.group.title"));
    expect(html).toContain(text("monitors.form.group.description"));
  });
});
