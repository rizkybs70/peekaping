import { test, expect, type Page } from '@playwright/test';

// The group tree: a group holds monitors, a group may sit in another group, the list draws the
// hierarchy folded by default, and deleting a group can take everything it holds with it. This is
// the UI half of the group work; the server half is in the Go tests.

const randomName = (prefix: string) =>
  `${prefix} ${Math.random().toString(36).substring(2, 10)}`;

async function createGroup(page: Page, name: string, parentLabel?: string) {
  await page.goto('/monitors/new');
  const type = page.getByRole('combobox', { name: 'Type', exact: true });
  await type.click();
  await page.getByRole('option', { name: 'Group', exact: true }).click();
  await expect(type).toHaveText('Group');

  await page.locator('input[name="name"]').fill(name);

  if (parentLabel) {
    // A group's form offers the group selector too: groups nest. The options are labelled with the
    // groups above them, so a nested one reads "outer / inner". The selector appears once the form
    // has the list of groups to offer, so wait for it rather than racing the query.
    const select = page.getByRole('combobox', { name: 'Parent group', exact: true });
    await expect(select).toBeVisible({ timeout: 15_000 });
    await select.click();
    await page.getByRole('option', { name: parentLabel, exact: true }).click();
    await expect(select).toHaveText(parentLabel);
  }

  await page.getByRole('button', { name: 'Create', exact: true }).click();
  await expect(page).toHaveURL(/\/monitors\/(?!new$)[A-Za-z0-9-]+$/, { timeout: 10_000 });
}

// A push monitor: a member with no target to reach, so the test needs no service to check
async function createMember(page: Page, name: string, parentLabel: string) {
  await page.goto('/monitors/new');
  const type = page.getByRole('combobox', { name: 'Type', exact: true });
  await type.click();
  await page.getByRole('option', { name: 'Push Monitor (external service calls a generated URL)', exact: true }).click();

  await page.locator('input[name="name"]').fill(name);

  const select = page.getByRole('combobox', { name: 'Parent group', exact: true });
  await expect(select).toBeVisible({ timeout: 15_000 });
  await select.click();
  await page.getByRole('option', { name: parentLabel, exact: true }).click();
  await expect(select).toHaveText(parentLabel);

  await page.getByRole('button', { name: 'Create', exact: true }).click();
  await expect(page).toHaveURL(/\/monitors\/(?!new$)[A-Za-z0-9-]+$/, { timeout: 10_000 });
}

const findCard = (page: Page, name: string) =>
  page.getByTestId('monitor-card').filter({ hasText: name });

const searchMonitors = (page: Page, name: string) =>
  page.goto(`/monitors?search=${encodeURIComponent(name.toLowerCase())}`);

test.describe('Monitor groups', () => {
  test('@critical a group holds its members, nests, shows the path, and takes them with it', async ({
    page,
  }) => {
    const outer = randomName('e2e group outer');
    const inner = randomName('e2e group inner');
    const member = randomName('e2e group member');

    await createGroup(page, outer);
    await createGroup(page, inner, outer);
    await createMember(page, member, `${outer} / ${inner}`);

    // The list starts folded: the member is not drawn until its group is opened. The whole list is
    // used, not a search: a search answers with the monitors whose name matches, so a group it
    // returns arrives without the monitors it holds and has nothing to fold open.
    await page.goto('/monitors');
    const outerCard = findCard(page, outer);
    await expect(outerCard).toBeVisible({ timeout: 10_000 });
    await expect(outerCard).toHaveAttribute('data-depth', '0');
    await expect(findCard(page, inner)).toBeHidden();
    await expect(findCard(page, member)).toBeHidden();

    await outerCard.getByTestId('monitor-group-toggle').click();
    const innerCard = findCard(page, inner);
    await expect(innerCard).toBeVisible();
    await expect(innerCard).toHaveAttribute('data-depth', '1');
    await expect(findCard(page, member)).toBeHidden();

    await innerCard.getByTestId('monitor-group-toggle').click();
    const memberCard = findCard(page, member);
    await expect(memberCard).toBeVisible();
    await expect(memberCard).toHaveAttribute('data-depth', '2');

    // The member's page names the groups above it, outermost first
    await memberCard.click();
    await page.waitForURL(/\/monitors\/[A-Za-z0-9-]+$/, { timeout: 10_000 });
    await expect(page.getByTestId('monitor-group-breadcrumb')).toHaveText(`${outer} / ${inner}`);

    // Deleting the outer group with the option checked deletes what it holds, however deep
    await searchMonitors(page, outer);
    await findCard(page, outer).click();
    await page.waitForURL(/\/monitors\/[A-Za-z0-9-]+$/, { timeout: 10_000 });
    await page.getByRole('button', { name: /delete/i }).click();
    await expect(page.getByText(/are you absolutely sure/i)).toBeVisible({ timeout: 5_000 });
    await page.getByTestId('delete-children-option').getByRole('checkbox').click();
    await page.getByRole('button', { name: 'Delete' }).click();
    await page.waitForURL('**/monitors', { timeout: 10_000 });

    for (const name of [outer, inner, member]) {
      await searchMonitors(page, name);
      await expect(page.getByText('No monitors found')).toBeVisible({ timeout: 10_000 });
    }
  });
});
