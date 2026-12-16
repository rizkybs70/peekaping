# This fork

[Peekaping](https://github.com/0xfurai/peekaping) is an open-source, self-hosted uptime monitor built
with Go and React. This repository is a fork of it that adds two things the upstream project does not
have yet:

1. **Monitor groups** with Uptime Kuma's semantics — a group is a monitor of its own, with its own
   schedule, heartbeats and notifications, whose status is the rollup of the monitors it holds. Groups
   nest.
2. **An ICMP ping check that behaves like Uptime Kuma's** — it keeps probing until the check's timeout
   instead of giving up on the first lost packet.

Everything else — the monitors, alert channels, status pages, maintenance, authentication, the API and
the deployment modes — is upstream Peekaping. This file documents the differences, so the upstream
docs at [docs.peekaping.com](https://docs.peekaping.com) stay usable for everything else.

The fork tracks upstream `main` and is meant to be read as a patch on top of it: it adds no
dependency, no build step and no configuration of its own.

## Monitor groups

A group is a monitor with `type: "group"`. It runs on its own interval like any other monitor, and its
check reads the last heartbeat of every monitor it holds. That is how Uptime Kuma models a group
(`server/monitor-types/group.js`), and it is what makes a group notify on its own state changes with no
group-specific notification code.

### Status rollup

| Members | Group status |
| --- | --- |
| at least one `DOWN` | `DOWN` |
| no `DOWN`, at least one `PENDING` | `PENDING` |
| all `UP` | `UP` |
| no members at all | `PENDING` ("Group empty") |
| every member paused | `UP` |
| a member under maintenance | counts as `UP` |
| a member never checked | `PENDING` |

The precedence is Uptime Kuma's: `DOWN` > `PENDING` > `UP`.

A group's status therefore lags a member's by up to one group interval. That is parity, not a bug:
upstream Kuma has the same lag, and the alternative — pushing a status change up the tree on every
member beat — means a burst of writes per beat per level.

### Nesting

Groups hold groups. The parent is the monitor column `parent_id` (nullable, no foreign key: SQLite
cannot drop a column that carries a self-referential FK later, so integrity is enforced in the service).
The tree is at most 64 levels deep. A monitor is refused as a parent when it is not a group, is not in
the same workspace, is itself, or already sits under the monitor being edited (a cycle).

`parent_id` has to be **present** in a `PUT /api/v1/monitors/{id}` body to change the tree:

- a string moves the monitor into that group,
- `null` takes it out of its group and back to the top level,
- leaving the field out keeps the monitor where it is.

`PATCH /api/v1/monitors/{id}` is the partial update and does not carry `parent_id` at all.

### Probes

A group runs on no probe. Its check reads its members inside the server's own process, which is where
their heartbeats are, so the server keeps no probe row for a group and its form does not ask for one:
a group is stored with an empty `probe_ids` whatever the request sends, and it needs no probe ticked to
be created.

### Deleting a group

`DELETE /api/v1/monitors/{id}` takes `delete_children`, default `false`:

- `false` — the group goes, its members are freed and become top-level monitors,
- `true` — everything the group holds is deleted too, children before the parents that hold them, at
  any depth.

Turning a group into another monitor type frees its members the same way.

### Maintenance on a group

A maintenance window on a group covers every monitor under it, at any depth, and nothing above it. A
member's own window does not put the group into maintenance.

## Group notifications

A group's channels are its own rows in `monitor_notifications`. Nothing is inherited from its members
and nothing is handed down to them: a group alerts on its own status changes, and a member alerts on
its own.

The group form has the same notification picker as every other monitor type, so channels can be
attached while creating or editing a group, several at a time, and cleared. Opening and saving the
form without touching the picker keeps what was stored.

A beat notifies on the transitions upstream Kuma notifies on — `UP→DOWN`, `DOWN→UP`, `PENDING→DOWN`,
`MAINTENANCE→DOWN` — plus a monitor's first beat. `resend_interval` works per monitor as before. A
group over flapping members relays every flap, which is why the ping change below matters.

## ICMP ping

Upstream's ping executor sends one echo request and waits out the monitor timeout for its reply, so a
single lost packet marks a host down.

Uptime Kuma runs the system `ping` command through `@louislam/ping` with `-c <ping_count>` and
`-w <timeout>`, and in `ping`'s own semantics `-c` counts the **replies** a run needs, not the packets
it sends: with `ping_count` 1 and a 24 s timeout it still transmits one packet a second for the whole
window, and reports the host alive when any probe was answered.

This fork's executor does the same over its own ICMP socket:

- an echo request every second (the ping command's default interval) until enough replies arrive, the
  deadline passes, or the socket fails,
- the deadline is the monitor's timeout (or the context deadline, whichever is sooner), and the number
  of sends is bounded by it, so a check cannot outlast its timeout,
- one answered echo is enough for `UP`, and the stored response time is that echo's round trip,
- total loss keeps the existing message (`no reply from <ip> within <timeout>`),
- IPv4 and IPv6, packet size, and the unprivileged datagram socket (with the kernel's ID rewrite) work
  as before; the socket is opened per check and closed on every path.

No new monitor field is involved: the check reads the monitor's `packet_size` and `timeout`, exactly as
before, and the payload keeps its existing default when `packet_size` is unset.

The system `ping` binary is still the fallback for hosts where no ICMP socket can be opened; it already
ran with `-c 1 -w <timeout>` and so has the same behaviour.

## Web app

- The monitor list is a tree and draws groups before standalone monitors at every level
  (`orderMonitorsForList` in `apps/web/src/app/monitors/monitors-tree.ts`), collapsible, with the
  member count on the group's card. The API still returns newest first; the ordering is the client's.
- The page loads a full page of monitors (100) so a group and its members land in the same response.
- The group form renders the group's own fields plus the shared notification picker.
- Every user-facing string has a key in all locale files.

## Database and API

| Change | Where |
| --- | --- |
| `monitors.parent_id` (nullable string) | migration `apps/server/cmd/bun/migrations/20261215120000_add_monitor_parent.go` |
| `parent_id` on create/update/read of a monitor | monitor module DTOs, `apps/server/docs/openapi.{json,yaml}` |
| `DELETE /api/v1/monitors/{id}?delete_children=true\|false` | monitor controller |
| `type: "group"` executor, registered on the server only | `executor.WithGroupChildren` |

The migration is additive: an existing install gains a nullable column and nothing else changes. The
probe binary carries no group code — a group's check reads this server's heartbeat store — so a remote
probe never receives one (`FindActiveByProbeAnyWorkspace` filters `m.type <> 'group'` for it), while the
local probe's page keeps them because the server's own scheduler is what runs them.

## Build and test

Same toolchain as upstream.

```bash
# server
cd apps/server
go build ./...
go vet ./...
go test -count=1 ./...            # full suite, several minutes
gofmt -l .

# web
cd apps/web
bun install                       # once, at the repo root
bun run build                     # tsc -b && vite build
node node_modules/vitest/vitest.mjs run
node node_modules/eslint/bin/eslint.js src

# end to end, against a running instance
PLAYWRIGHT_BASE_URL=http://localhost:8383 \
  node node_modules/@playwright/test/cli.js test --project=chromium e2e/monitor-groups.spec.ts
```

Single-image build, the same one upstream publishes:

```bash
docker build -f Dockerfile.single -t peekaping:fork .
docker run -d --restart=unless-stopped -p 8383:8383 \
  -e DB_NAME=/app/data/peekaping.db -v $(pwd)/data:/app/data peekaping:fork
```

## Known limitations

- No `weight` column, so the tree's ordering inside a level is group-first, then active, then name.
  Uptime Kuma's manual weight ordering is not available.
- Upstream's `upside_down`, `max_redirects` and `ip_family` monitor fields are still not implemented;
  this fork does not add them.
- A monitor's `timeout` must stay at or below 0.8 × its `interval`, so a Kuma monitor configured with a
  timeout above that cannot be represented.
- A group status follows its members with up to one interval of lag (see above).
- The e2e specs need a running instance; they register the install's first user on an empty database.
- The nesting paths are covered on SQLite; the PostgreSQL subtests are the same code path but are only
  run when `PEE_TEST_POSTGRES_DSN` is set.

## Resource impact

Measured on a single-image install with ~20 monitors and one group: the process stays between roughly
35 and 65 MB of RSS, and a group check adds no network probe of its own (it reads its members' last
heartbeats). The ICMP change costs one echo per second only while a target is not answering; a target
that answers ends the check on the first echo, as before.

## Attribution and license

This fork is MIT-licensed, like upstream Peekaping: see [LICENSE](./LICENSE), which keeps the upstream
copyright. Group monitor semantics follow Uptime Kuma
([louislam/uptime-kuma](https://github.com/louislam/uptime-kuma), MIT), and the ping behaviour
deliberately mirrors what its monitoring loop does with the `ping` command. Issues and pull requests
about upstream Peekaping belong in [0xfurai/peekaping](https://github.com/0xfurai/peekaping).