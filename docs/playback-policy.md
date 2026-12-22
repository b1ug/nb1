# Playback policy

[简体中文](playback-policy.zh-CN.md)

**Check compatibility.** Run `nb1 playback status` with the current profile before adding a schedule. v0.1.4 rejects the `playback` configuration section. Read [upgrade and rollback](install.md#trying-this-branch-and-rolling-back) before editing an existing profile.

Playback policy decides whether the daemon admits a new light Job. It is shared by HTTP, MCP and daemon-backed CLI submissions, including Actions, Sequences, Patterns and Triggers. Preview, status, cancellation and other management requests remain available while playback is suppressed.

`nb1 control --direct run` checks its persistent policy before opening USB and again on submission. It cannot see or change the daemon’s in-memory override or history. Legacy root commands that open USB directly do not use the daemon admission path. Use the managed daemon interfaces when temporary overrides and request history must be shared across clients.

When omitted, `mode` defaults to `always` and `timezone` to `local`. Empty strings are invalid for either field. The daemon reads the persistent policy at startup. Restart it after editing `config.yaml`.

## Persistent configuration

```yaml
playback:
  mode: always       # always | weekly | never
  timezone: local    # local or an IANA name such as America/Los_Angeles
  history_limit: 100 # 1–10000 in-memory policy decisions
  weekly: {}
```

`weekly` permits only the listed windows. A day without an entry can still receive the previous day’s overnight window. Each weekday can start at most one allow window, using 24-hour `HH:MM` values and a start-inclusive, end-exclusive boundary.
The `local` timezone uses the machine's local zone; an IANA timezone uses Go's embedded timezone database fallback so the same config works on macOS, Linux and Windows without an extra module.

```yaml
playback:
  mode: weekly
  timezone: Asia/Shanghai
  history_limit: 100
  weekly:
    mon: {start: "08:00", end: "20:00"}
    tue: {start: "08:00", end: "20:00"}
    wed: {start: "08:00", end: "20:00"}
    thu: {start: "08:00", end: "20:00"}
    fri: {start: "08:00", end: "20:00"}
```

An overnight window must say so explicitly:

```yaml
playback:
  mode: weekly
  timezone: local
  weekly:
    fri:
      start: "22:00"
      end: "02:00"
      overnight: true
```

This window opens Friday at 22:00 and closes Saturday at 02:00. Friday at 01:00 falls under Thursday's schedule. A separate Saturday window starts at its own configured time. Use `never` for no scheduled playback or `always` for all-day playback. Equal window endpoints are invalid.

### Example with quiet hours every night

To block new playback from 01:00 through 07:59 every day in Shanghai, allow playback from 08:00 until 01:00 the next day. Use this complete `playback` section in place of the previous examples.

```yaml
playback:
  mode: weekly
  timezone: Asia/Shanghai
  weekly:
    mon: {start: "08:00", end: "01:00", overnight: true}
    tue: {start: "08:00", end: "01:00", overnight: true}
    wed: {start: "08:00", end: "01:00", overnight: true}
    thu: {start: "08:00", end: "01:00", overnight: true}
    fri: {start: "08:00", end: "01:00", overnight: true}
    sat: {start: "08:00", end: "01:00", overnight: true}
    sun: {start: "08:00", end: "01:00", overnight: true}
```

After restarting the daemon, check `nb1 playback status`. At 01:00, new requests using `reject`, `queue` or `preempt` are suppressed. A running Job can finish, a queued Job can still start, and a held color can remain on. At 08:00 the daemon accepts new requests again. These times assume no active override.

## Temporary override

The daemon holds one temporary override at a time:

```sh
nb1 playback status
nb1 playback override suppress --for 1h
nb1 playback override permit --for 15m
nb1 playback override clear
nb1 playback requests --limit 20
```

Playback commands apply to the entire daemon. They reject explicit `--device` and `-d` flags. Before changing or clearing an override, unset `NB1_DEVICE` if it is nonempty. A saved profile device does not narrow the override. Status and history remain available with `NB1_DEVICE` set. Supply `--for` once when setting an override. History accepts at most one decimal `--limit`.

`suppress` blocks new playback regardless of the persistent mode. `permit` allows it regardless of that mode. A new override replaces the previous one. `clear` returns immediately to the persistent policy. Overrides expire automatically, last at most 720 hours, and disappear when the daemon restarts.

## HTTP and MCP

| Operation | Behavior |
| --- | --- |
| `GET /v1/playback` | Read persistent mode and effective `allowed` / `suppressed` status, reason and active override. |
| `GET /v1/playback/requests?limit=20` | Read newest policy decisions, up to the configured history limit. |
| `POST /v1/playback/override` | Body: `{"mode":"suppress","duration_ms":3600000}` or `{"mode":"permit","duration_ms":900000}`. |
| `DELETE /v1/playback/override` | Clear the temporary override. |

Only the requests endpoint accepts a query string. Supply a single `limit` from 1 to 10,000 or omit it to use `history_limit`. Results are capped at the configured history limit. Overrides apply across the daemon. A query such as `?serial=20000001` is rejected and leaves the override unchanged.

MCP exposes matching `get_playback_status`, `list_playback_requests`, `set_playback_override` and `clear_playback_override` tools. Remote HTTP and MCP use the existing HTTPS Bearer authentication. The loopback API keeps its existing optional token setting.

The connected daemon must support Playback policy on its sequence-v1 API. If an older daemon reports an unknown route, use a matching daemon and MCP version. If a set or clear operation returns `outcome_unknown: true`, read `get_playback_status` before deciding whether to send another change. Repeating a set starts a new override duration.

A rejected playback submission returns HTTP `423` with code `playback_suppressed`. It creates no Job, does not enter a device queue, sends no hardware command and is not replayed automatically after the policy changes. The client can retry as a new request when playback is allowed.

The bounded decision history stores only a timestamp, decision, reason, request kind, target and supplied request/Job ID. It stores no Action, Sequence, Pattern body or user text. It is in memory, newest first, defaults to 100 entries, and is cleared on daemon restart. It records policy decisions, not proof of successful physical light output.

## Boundaries

Once a request resolves to a managed device, suppression takes precedence over offline or busy errors. This includes the daemon's default device. An invalid request or unresolved route can still fail before the policy check. Looking up a retained Job by its original ID does not start another Job.

The `always`, `weekly` and `never` values are Playback modes. This feature does not read macOS Focus, Windows quiet time or Linux desktop notification settings. A request policy decision controls new work only; cancellation, Job lookup and diagnostics remain available. A Job already admitted is not stopped when a weekly window closes or an override changes.
