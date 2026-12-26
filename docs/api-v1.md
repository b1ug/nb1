# API v1 implementation

This page documents the daemon’s sequence-v1 HTTP contract and the matching `nb1 control` operations. `GET /` identifies the running executable and lists its live route profile; `api_version` identifies the wire contract, while `build.version` identifies the binary.

The [v0.1.5 API](https://github.com/b1ug/nb1/blob/v0.1.5/docs/api-v1.md) includes playback schedules and temporary overrides. The [v0.1.4 API](https://github.com/b1ug/nb1/blob/v0.1.4/docs/api-v1.md) supports per-device queues and preemption. It lacks the `/v1/playback` routes and rejects the `playback` configuration section. Its welcome response may report `development` or omit routes. See [upgrade and rollback](install.md#upgrade-and-rollback).

The [OpenAPI 3.1 contract](api-v1.openapi.json) describes the current HTTP operations, request and response schemas, constraints and software-fixture examples. The valid saved-color name `resolve` has a concrete PUT operation alongside POST color resolution.

## User configuration

On macOS and Linux, the profile is `$XDG_CONFIG_HOME/nb1/config.yaml`. An empty or unset `XDG_CONFIG_HOME` selects `~/.config/nb1/config.yaml`. A nonempty XDG root must be absolute; relative values report an error. Windows keeps its native user configuration location, normally `%APPDATA%\nb1\config.yaml`, and ignores XDG for this selection. Select a file with `--config`, then `NB1_CONFIG`, then the default profile path, in that order. When the optional default profile is absent, the existing `setting.yaml` lookup remains available. An explicitly selected missing or invalid file reports an error.

```sh
nb1 config path
nb1 config init
nb1 config show
```

`config init` targets the selected profile path, creates a private template and refuses to overwrite an existing file. Before that profile exists, `config path` and `config show` may report the existing `setting.yaml` fallback. Its empty `device` and `server.devices` fields leave device selection to the user. These commands do not enumerate USB or start a daemon. `config show` reports settings resolved from the selected file, defaults and environment, including `NB1_DEVICE`, `NB1_PORT` and `NB1_LIBRARY_DIR`. It does not inspect or reload the running daemon.

```yaml
device: ""
server:
  devices: []
  listen: "127.0.0.1:5885"
jobs:
  terminal_limit: 16384
  terminal_ttl: 30m
playback:
  mode: always
  timezone: local
  history_limit: 100
  weekly: {}
library_dir: ""
```

`device` is an empty string or a quoted eight-hexadecimal-digit serial. `server.devices` is an explicit list of such strings. `jobs.terminal_limit` is a positive integer and `jobs.terminal_ttl` is a positive duration, such as `30m` or `1h`. These are defaults that users may change. An empty `library_dir` selects `library` under the same application root as the default profile, including the selected XDG root on macOS/Linux. A custom library path must be absolute.

`playback` is the persistent admission policy for daemon-managed playback. It defaults to `always`; see the [Playback policy guide](playback-policy.md) for `weekly`, `never`, temporary daemon overrides and in-memory request history. The daemon reads this section at startup.

To allow a client on another computer, set `server.remote.enabled` and configure the separate HTTPS listener, certificate, key and Bearer token. Its `/v1` routes and Streamable HTTP `/mcp` share this daemon. The loopback listener has its own optional `server.local_token_file`. Default settings enable only the tokenless loopback listener. [Remote and local configuration](remote-access.md)

Selecting a different configuration file keeps the application's default storage base stable. Device ownership keeps its established native OS policy, `os.UserConfigDir()/nb1/device-locks`. On macOS this is `~/Library/Application Support/nb1/device-locks`, separate from the XDG profile and library. Retaining this coordination directory lets controllers share the default device lease. An explicit lock-directory override must be shared by every controller accessing that device. Profile and library files remain in their existing locations until the user explicitly chooses another location; this path policy performs no file migration.

## Actions and sequences

An Action describes intent; a Sequence specifies exact targets and timing. Both use the same execution core. Their defaults differ: `set`, `off` and `fade` always hold their final output, while a raw Sequence defaults to `on_finish: "off"`.

### Action fields

`kind` is required and accepts exactly the nine lowercase names below. Each row lists all action-specific fields. Fields belonging to another Action are rejected, even when their value is zero. For example, `off` accepts no `color`, and `set` accepts neither `cycles` nor `on_finish`.

| Field | Required / omitted behavior | Accepted values |
| --- | --- | --- |
| `kind` | Required. | `set`, `off`, `fade`, `blink`, `breathe`, `pulse`, `alternate`, `orbit`, `rainbow`. |
| `led` | Optional, defaults to `0`; available on every Action except `alternate` and `orbit`. | Integer `0` for all outputs, `1` or `2` for a physical channel. |
| `color` | Required on `set`, `fade`, `blink`, `breathe` and `pulse`. | One ColorInput, described below. |
| `colors` | Required on `alternate` and `orbit`. | Exactly two ColorInputs; there is no default color pair. |
| `leds` | Optional on `alternate` and `orbit`, defaults to `[1,2]`. | Exactly `[1,2]` or `[2,1]`; order assigns the two colors. |
| `cycles` | Optional on the six finite repeating effects, defaults to `1`. | Positive integer, further limited by the compiled Step count and 24-hour budget. No unlimited repeat. |
| `on_finish` | Optional on those repeating effects, defaults to `"off"`. | `"off"` or `"hold"`; `""` is invalid. Not accepted on `set`, `off` or `fade`, which always hold. |

All Action durations are integer milliseconds. Use nonnegative integer JSON notation, without strings, signs, decimal points or exponents. Fade durations use 10ms units; a period or hold value need not be a multiple of 10 unless stated.

| Action | Required beyond `kind` | Timing fields: omission default; inclusive range | Compiled Steps per cycle / maximum `cycles` |
| --- | --- | --- | --- |
| `set` | `color` | No timing fields. One immediate update, then hold. | 1 / not accepted |
| `off` | None | No timing fields. Sets the selected output to black, then holds. The Job admission policy controls any interruption. | 1 / not accepted |
| `fade` | `color`, `duration_ms` | `duration_ms`: required, 10–600,000, multiple of 10. Starts from the current device color, then holds the target. | 1 / not accepted |
| `blink` | `color` | `on_ms`: 250; 10–3,600,010. `off_ms`: 250; same range. These include each update's 10ms allowance. | 2 / 512 |
| `breathe` | `color` | `period_ms`: 2,000; 330–9,600,314. A symmetric envelope, currently 16 fades plus the initial black Step. | 17 / 60 |
| `pulse` | `color` | `attack_ms`: 60; 10–600,000, multiple of 10. `decay_ms`: 240; same range and unit. `rest_ms`: 700; 0–3,600,000. | 3 / 341 |
| `alternate` | `colors` | `period_ms`: 2,000; 40–7,200,040. Two colors exchange assignments through four ordered immediate writes. | 4 / 256 |
| `orbit` | `colors` | `period_ms`: 3,000; 200–2,400,000. Four paired fades with shifted brightness; uses interval timing. | 4 / 256 |
| `rainbow` | None | `period_ms`: 3,000; 150–4,200,143. Seven fixed anchors, returning to red. | 8 / 128 |

The per-row cycle maximum is an additional ceiling, not a promise that every duration fits. Every compiled Action must also fit 1,024 executed Steps and 86,400,000ms nominal duration. The seven Rainbow anchors are `#ff0000`, `#ffa500`, `#ffff00`, `#00ff00`, `#0000ff`, `#4b0082` and `#8f00ff`; the eighth Step returns to the first color. Preview the compiled plan to inspect rounded fade times and update allowances.

### ColorInput

ColorInput is an authoring value used in Action `color` / `colors`, Sequence Target `color` (in `initial` and `steps`), and color resolution or saving. It has no omitted-color default.

| Form | Example | Rules |
| --- | --- | --- |
| Named color | `"rebeccapurple"` | One of 148 frozen opaque CSS names. ASCII case-insensitive; surrounding ASCII whitespace is trimmed. `transparent` and `currentColor` are not supported. |
| Hex | `"#369"`, `"#336699"` | Exactly three or six hex digits after `#`, case-insensitive. Surrounding ASCII whitespace is trimmed. Alpha and bare hex without `#` are not accepted. |
| RGB8 | `{"space":"rgb8","r":32,"g":96,"b":128}` | Exactly these four fields, all required. Channels are integers 0–255. |
| HSV / HSB | `{"space":"hsv","h_deg":210,"s_pct":75,"v_pct":50}` | Exactly these four fields, all required. `h_deg`: 0–360 inclusive, with 360 equivalent to 0. `s_pct` and `v_pct`: 0–100 inclusive. HSB uses this same `hsv` wire form; `space:"hsb"` is not accepted. |
| Local alias | `"@status-ok"` | Exact lowercase name matching `[a-z][a-z0-9-]{0,31}` after `@`; no surrounding whitespace. Requires a readable local library and an existing saved color. |

RGB8 channels reject decimal points, signs and exponent notation. HSV channels accept ordinary nonnegative decimal numbers with at most six fractional digits, without signs or exponents. HSV conversion rounds each final RGB8 channel to the nearest integer, with halves rounded upward. Objects do not default any channel. Arrays, CSS function strings such as `rgb(...)`, HSL and alpha are not part of this grammar.

A ColorInput is limited to 4,096 encoded JSON bytes. An ordinary color string is limited to 64 decoded bytes before trimming. Resolution returns lowercase exact `#rrggbb`; it performs no extra host gamma correction or optical calibration. A missing alias is an invalid color (`400 invalid_request`), while an unavailable or unreadable library produces `503 unavailable`.

### Sequence and Step fields

Sequence describes the low-level host plan. Authored Target colors accept the same ColorInput forms as Actions: Hex3/Hex6, names, RGB8/HSV objects and local aliases. The core resolves them before preview, playback or Pattern saving. Normalized responses and saved Patterns contain only exact lowercase Hex6 colors; they freeze the resolved values.

| Sequence field | Required / omitted behavior | Accepted values |
| --- | --- | --- |
| `timing` | Required. | `"serial"` or `"interval"`. |
| `steps` | Required. | 1–1,024 Step objects in execution order; `[]` is invalid. |
| `initial` | Required for `interval`; forbidden for `serial`, including an empty array. | One or two Target objects with distinct physical `led` values `1` / `2`. Applied once before all repetitions. |
| `repeat` | Optional, defaults to `1`. | Positive integer with `len(steps) * repeat <= 1024`; explicit `0` is invalid. |
| `on_finish` | Optional, defaults to `"off"`. | `"off"` or `"hold"`; empty string is invalid. |

| Step / Target field | Required / omitted behavior | Accepted values |
| --- | --- | --- |
| Step `targets` | Required. | Serial: exactly one Target. Interval: same count and LED order as `initial`. |
| Step `fade_ms` | Optional, defaults to `0`. | Integer 0–600,000, multiple of 10. Zero selects an immediate update through the compatible fade command. |
| Step `hold_ms` | Serial only; optional, defaults to `0`. Forbidden in interval Steps, including `0`. | Integer 0–3,600,000. |
| Step `interval_ms` | Required for interval Steps; forbidden for serial Steps. | Integer 50–600,000, at least `fade_ms`. |
| Target `led` | Required, including when selecting all outputs. | Serial: `0`, `1` or `2`. Interval / initial: `1` or `2`, without duplicates. No string selector. |
| Target `color` | Required. | One ColorInput as defined above. For example, `"#abc"` becomes `"#aabbcc"` and `"red"` becomes `"#ff0000"`. Normalized output always uses lowercase Hex6. |

All timing, repetition and LED fields above use integer JSON numbers, not quoted numbers, decimal or exponent notation. ColorInput channel numbers follow their own rules above. The entire plan must fit the 1,024 executed-Step and 24-hour nominal budgets. There is no unbounded or implicit infinite Sequence.

Serial nominal duration is `repeat * sum(fade_ms + hold_ms + 10)`. Interval nominal duration includes `10ms * len(initial)`, the repeated intervals and any final settling allowance. The default Pulse expands to 1,030ms; one default Orbit cycle has 3,000ms of intervals plus 40ms of initial/final allowances, totaling 3,040ms.

These are host scheduling budgets, not optical deadlines. Native I/O, timer lateness, observations and cleanup can extend wall time. Interval target writes are ordered with device-update spacing, not simultaneous; a late interval does not cause a burst of catch-up writes. Host Sequences do not upload a DeviceSequence or write device Flash.

Create an input file with one Action or Sequence, for example `{"action":{"kind":"pulse","color":"lime","cycles":2}}`. Run it directly with the CLI; a prior preview is optional.

```sh
nb1 control --endpoint http://127.0.0.1:5885 run action.json --wait
nb1 control --endpoint http://127.0.0.1:5885 state
nb1 control --endpoint http://127.0.0.1:5885 job j_7K3XJNY9ZM
nb1 control --endpoint http://127.0.0.1:5885 cancel j_7K3XJNY9ZM --wait
```

Use `nb1 control preview action.json` separately when you want to inspect the compiled plan without playback.

For `control run [SERIAL] FILE` and `control state [SERIAL]`, select the device from an explicit positional serial, root `--device`, `NB1_DEVICE`, or profile `device`, in that order. An explicit or preferred target is retained even when offline or missing; the command reports that target's result and never substitutes another device.

With no selected target, the client reads the daemon's cached configured-device list, sorts it by serial and chooses the first device whose cached `connection` is `"online"`. If none is online, it chooses the first serial so `state` can show its actual status and `run` can report the daemon's submission error. Unknown or missing connection states are not treated as online. An empty list reports an error. With two or more configured devices, a short English notice on stderr identifies the count, selected serial and `--device SERIAL` override; stdout remains the same JSON result. The choice is made once per invocation. A later connection failure, busy device or uncertain submission never triggers a second-device attempt.

This lookup uses the running daemon’s cached device list. Direct execution still requires its own explicit or preferred serial. Use `control run FILE --daemon-default` to delegate routing to the daemon. A positional serial, `--device` or `NB1_DEVICE` still takes precedence. For HTTP and MCP playback, an explicit `serial` takes priority. If omitted, the daemon uses the Trigger binding when present, then the configured default. With neither, it selects the sole managed device or returns `target_required` if several are managed. The opt-in `server.default_device_fallback: single_online` applies only when the implicit configured default is unavailable and exactly one managed device is online. The daemon never substitutes another device for an explicit or bound target. See the [Trigger routing and default devices](trigger-routing.md) guide for precedence and recovery behavior.

`control preview FILE` leaves `serial` absent by default, including when the profile has a preferred device. Add `--serial SERIAL` explicitly for the selected device's cached capability check.

## Daemon selection and connection failures

By default, `control` calls the selected loopback daemon. It does not start a daemon or
silently fall back to USB. A failed connection gives commands for explicitly
starting `nb1 server --devices SERIAL --listen HOST:PORT`, starting a previously
installed user service with `nb1 service start`, or inspecting USB directly with
the separate basic command `nb1 --device SERIAL read state`.

The hint uses the requested device and endpoint when known. A lost submission
response still preserves its original Job ID and query command; it is not
treated as proof that the daemon never received the request. No automatic
resubmission occurs. Choose `control --direct run` explicitly for a new foreground
Action/Sequence run; it does not replay an uncertain daemon submission.

## HTTP operations

These operations are the current runtime's API v1 route table. Success bodies are the values described below, without a surrounding `result` wrapper. They use JSON with `Cache-Control: no-store`. Preview compiles and optionally checks cached capabilities; it never starts playback.

`GET /` returns a JSON welcome and discovery document with the executable version, API profile, endpoint directory, configured default device and cached device states. This is a snapshot; it performs no USB I/O. The page at `console_url` is the embedded **nb1 Workbench**, currently served at `/demo/`. `/demo/` is a browser console/static-resource route, not an HTTP API endpoint. Use `GET /healthz` for a minimal liveness check and `/v1/service-status` for cached device counts.

### Common request rules

- Body-bearing operations require `Content-Type: application/json`; media-type parameters such as `charset=utf-8` are accepted. The entire body, including whitespace, is limited to 1,048,576 bytes. Each embedded ColorInput has its smaller 4,096-byte limit.
- Send one valid Unicode JSON object. Unknown, duplicate or incorrectly cased keys, trailing values, excessive nesting beyond 64 levels and explicit `null` anywhere are rejected. Omit an optional field to select its documented default; `null` does not mean omission.
- Empty values are not general defaults. `id: ""` requests Job ID generation; `title: ""` clears a Pattern title. Empty `serial`, `pattern_id`, `color`, `timing` or `on_finish`, and empty required target/Step arrays, are invalid.
- Preview, Job, device and library routes reject query parameters, including a bare trailing `?`, except for one optional `serial` query on Job cancellation. Job lookup/cancel and device/library GET routes accept no body, including `{}` or a chunked body. `Content-Type` is unnecessary when there is no body. The shared `/healthz` and `/v1/transport-metrics` handlers currently check only the method and do not inspect body/query values; clients should send neither.
- On the local listener, use a loopback Host. Device, Job and library routes accept same-origin browser requests and clients with no Origin. Two read-only browser diagnostics also accept the website origin `https://b1ug.github.io` (shared by its project Pages) and HTTP or HTTPS loopback origins, including local previews.
- On the optional HTTPS listener, send `Authorization: Bearer <token>` on every request and use the configured authority, including its port. If present, `Origin` must match the HTTPS origin. Query `GET /v1/devices` for device state. `/healthz`, `/v1/presence`, `/v1/service-status` and `/demo/` are local endpoints.
- WebHID sends a simple GET without credentials, custom headers, body or query to the selected loopback daemon port (default 5885). v0.1.2 used 8931. Profiles or service definitions that specify 8931 retain that port after upgrading. The browser may ask for local-network permission. WebHID checks `/v1/presence` first. A matching marker confirms nb1 answered. It then requests `/v1/service-status` once on the same port. A valid summary confirms HTTP liveness (the same signal as `/healthz`) and reports cached device totals. API clients can request the summary directly. `configured` counts its configured device workers. `online` counts workers whose last connection state is `online`. A zero count is a known result. A `null` devices field means the snapshot is unavailable. Reading status does not refresh USB or identify which light, if any, the process owns.
- With `server.local_token_file` set, `GET /healthz` and the constant `GET /v1/presence` marker remain public on loopback. `GET /v1/service-status` and other API calls require a Bearer token. The embedded debugger returns `403 workbench_unavailable` in this mode.
- If the marker succeeds but the summary is unavailable, WebHID shows the responding daemon with device status unknown. If WebHID cannot confirm the marker, it reports presence as unconfirmed. Older versions, an incorrect port or browser permission can prevent the check.

### Requests and success statuses

| Request | Required input | Optional input / omission default | Success |
| --- | --- | --- | --- |
| `GET /` | No body or query. | None. | `200`, service/build identity, current API directory and cached device summary. |
| `POST /v1/preview` | Exactly one of `action`, `sequence`, `pattern_id`. | `serial`: omitted means compile without a device check. | `200`, Preview object. |
| `POST /v1/jobs` | Exactly one of `action`, `sequence`, `pattern_id`, `trigger`. | `serial`: omitted delegates target selection to the daemon. `id`: omitted or `""` generates an ID. `policy`: omitted means `reject`. | `202` for new acceptance; `200` for matching replay. Both return a Job and `Location: /v1/jobs/{id}`. |
| `GET /v1/playback` | No body or query. | None. | `200`, effective Playback Status, persistent mode, reason, evaluation time and optional temporary override. |
| `GET /v1/playback/requests` | No body. | One `limit` from 1 to 10,000. Omission uses `playback.history_limit`. Valid values above the configured limit are clamped to it. | `200`, newest-first in-memory Playback policy decisions. |
| `POST /v1/playback/override` | `mode`: `suppress` or `permit`; `duration_ms`: integer 1–2,592,000,000. No query parameters. | None. | `200`, updated Playback Status. The new override replaces any active override. |
| `DELETE /v1/playback/override` | No body or query. | None. | `200`, Playback Status after clearing the override. |
| `GET /v1/jobs/{id}` | Job ID in the path; no body. | None. | `200`, Job object, including when that Job failed. |
| `POST /v1/jobs/{id}/cancel` | Job ID in the path; no body. | Query `serial`: require the accepted Job's serial to match. Omit it for ID-only cancellation. | `202` while cancellation remains in progress; `200` when already terminal or cancelled before execution. Returns the current Job. |
| `POST /v1/colors/resolve` | `color`: one ColorInput. | None. | `200`, `{"color":"#rrggbb"}`. Does not save or play. |
| `GET /v1/colors` | No body. | None. | `200`, array of Color records; empty library returns `[]`. |
| `PUT /v1/colors/{name}` | Color name in the path and `color`: one ColorInput in the body. | None. | `200`, saved Color record, for both create and replacement. |
| `GET /v1/patterns` | No body. | None. | `200`, array of `{id,title?}` summaries; no Sequence payloads. Empty library returns `[]`. |
| `GET /v1/patterns/{id}` | Pattern ID in the path; no body. | None. | `200`, complete Pattern record. |
| `PUT /v1/patterns/{id}` | Pattern ID in the path and exactly one of `action` or `sequence` in the body. | `title`: omitted or `""` means no title, replacing any previous title. | `200`, complete saved Pattern, for both create and replacement. Does not play. |
| `GET /v1/triggers` | No body or query. | None. | `200`, sorted mapping records. An absent mapping file returns `[]`. |
| `GET /v1/triggers/check` | No body or query. | None. | `200`, `{"items":[...]}` with saved Pattern and device binding diagnostics. An absent mapping file yields an empty `items` array. |
| `GET /v1/devices` | No body. | None. | `200`, configured device states, sorted by serial; `[]` when none are configured. Does not discover USB. |
| `GET /v1/devices/{serial}` | Configured serial in the path; no body. | None. | `200`, one cached Device object. An unmatched serial returns `404`. |
| `GET /v1/devices/{serial}/flash/reset-ticket` | Explicit eight-hex-digit serial. | No body or query. | `200`, one-use ticket. |
| `POST /v1/devices/{serial}/flash/reset` | Same serial, `X-NB1-Flash-Ticket` header and a JSON object. | Omit `preset` for `off`, or choose `off`, `rainbow`, `starlight`, `fireflies`. | `200`, [Flash reset receipt](#device-flash-reset). |
| `GET /v1/presence` | No fields. | None. | `200`, `{"service":"nb1","api_version":"v1"}`. Constant marker, independent of connected devices. |
| `GET /v1/service-status` | No fields. | None. | `200`, `{"service":"nb1","api_version":"v1","health":"ok","devices":{"configured":2,"online":1}}`. The `devices` value can also be `null`. |
| `GET /healthz` | No fields. | None. | `200`, `{"status":"ok","api_version":"v1"}`. HTTP health does not imply device availability. |
| `GET /v1/transport-metrics` | No fields. | None. | `200`, TransportMetric array; `[]` when no counters are available. |

There are no body fields beyond those listed for each operation. For example, Pattern PUT accepts no body `id` or `pattern_id`; Color PUT accepts no body `name`. `PUT /v1/colors/resolve` saves a color whose valid name is `resolve`; `POST` at that same path resolves a color without saving.

Job IDs and Pattern IDs are case-sensitive strings of 1–64 ASCII letters, digits, hyphens or underscores. Saved color names are case-sensitive lowercase strings matching `[a-z][a-z0-9-]{0,31}`. Preview/submission `serial` is optional; when present it must be a nonempty string of 1–128 ASCII letters, digits, hyphens or underscores. It must exactly match a configured device to execute. This HTTP grammar is wider than the profile's eight-hex-digit device setting. The device GET performs a direct cached lookup; an unmatched path value returns `404`, rather than a separate serial-format error.

An execution input can refer to a locally saved Pattern with `{"pattern_id":"gentle-pulse"}`. That reference is required to exist when compiling a new input. Pattern PUT instead requires an Action or Sequence and freezes its resolved Sequence. A matching replay of a retained Job returns the original Job before reading the current library.

### Choosing what happens on a busy device

The optional Job field `policy` applies to Actions, Sequences, saved Patterns and Triggers. The daemon resolves and validates the new Job before changing playback on its selected serial.

| Policy | Effect on the selected device |
| --- | --- |
| `reject` (default) | Start on an idle device. Return `409 device_busy` when another Job is active or waiting. |
| `queue` | Join the end of this device’s waiting list. Jobs with this policy play in admission order. |
| `preempt` | Request cancellation of the active Job and put the new Job first in line. Existing waiting Jobs keep their relative order. |

For example, if A is playing and B and C are waiting, submitting D with `preempt` gives playback order D, B, C once A finishes its cleanup. A cancelled Job never resumes. An in-flight USB call can delay handover. A cleanup failure marks affected waiting Jobs failed. Use `GET /v1/jobs/{id}` for each outcome. Other serials have independent workers.

A missed host interval deadline fails the current Job and stops further target writes for that Job. The worker requests off and reads the device state. If both operations succeed, the device stays online and the next queued Job can run. A device I/O or cleanup failure still takes the handle offline and fails affected waiting Jobs.

Each device has room for eight waiting Jobs by default, including a waiting preemption. A full queue rejects new waiting Jobs. While a preemption is pending, a second preemption is rejected before it can affect playback. After a lost response, query the original Job ID on the same daemon. Do not automatically resubmit. A matching replay while the record is retained never triggers a second interruption.

```sh
nb1 control run 20000001 notice.json --policy queue --id notice-1
nb1 control emit build.failed --policy preempt --id build-42
```

`--policy` is a daemon option. Direct USB execution has no shared Job queue. Omit the field with v0.1.3. Starting with v0.1.4, the daemon supports all three busy policies. In v0.1.5, the [playback schedule](playback-policy.md) also applies to new Jobs under every busy policy. An existing queued Job can start after a window closes.

### Preview and Job responses

Preview always returns `sequence` (the normalized plan), `total_steps` (integer 1–1,024, including repeats), `nominal_duration_ms` (integer milliseconds within the 24-hour budget), `required_capabilities` (string array) and `device_check`:

| `device_check.status` | Meaning |
| --- | --- |
| `not_requested` | `serial` was omitted. No device was selected. |
| `unknown` | The configured device is not online or has no cached capabilities; `reason` explains this. |
| `unsupported` | Cached online capabilities do not cover the compiled plan; `reason` explains this. |
| `supported` | The cached profile covers the plan. Admission can still fail later because the device became busy or offline. |

An unconfigured serial produces `404`; it is not an `unknown` check result. An online device with a nonempty capability list that lacks a required capability produces a successful Preview with `unsupported`, while submitting that plan produces `422 unsupported_capability`. An empty capability list remains `unknown`.

Serial plans require `set`, `sequence` and `raw-rgb`; interval plans require `set`, `raw-rgb` and the current `mk2-basic` profile. Both add `hold` when `on_finish` is `"hold"`. The returned `required_capabilities` contains these public names; it is not an assurance of physical support for an untested device generation.

| Job field | Presence / meaning |
| --- | --- |
| `id`, `serial` | Always present. Identify this accepted execution and device. |
| `target_source` | Present for routed requests. Values are `request`, `trigger`, `default`, `single_device`, and `fallback`. Omitted for ordinary explicit v1 submissions. |
| `status` | Always present: `queued`, `running`, `cancelling`, `succeeded`, `cancelled` or `failed`. |
| `completed_steps`, `total_steps` | Always present integers, with `0 <= completed_steps <= total_steps <= 1024` and `total_steps >= 1`. Counts include repetitions, exclude initial interval targets and cleanup. Progress counts host Step/interval completion, not optical settling. |
| `created_at` | Always present, UTC timestamp. |
| `started_at` | Omitted until execution starts; can remain omitted for a queued Job cancelled before execution. |
| `finished_at` | Omitted until terminal. Its presence identifies a terminal Job. |
| `error` | Omitted when empty. On failure, a human-readable explanation; it is not a nested HTTP error object. |

Timestamps use RFC 3339 format and can contain fractional seconds. A `202` submission or cancel response acknowledges a state transition, not successful playback or darkness. Poll the original Job ID. A cancellation racing with completion can return the existing successful terminal Job. Repeating cancellation on a terminal Job returns its unchanged status and completion time.

For a Job that actually started, successful or cancelled terminal publication follows device cleanup and readback. Cancelling a still-queued Job removes it without executing its device writes; it does not perform a new cleanup/readback or turn off another Job. Cleanup or readback failures take precedence and can produce `failed` even after cancellation was requested. A failed Job does not guarantee the device is off.

### Device, library and metric responses

| Record | Fields and omission rules |
| --- | --- |
| Device | Always includes `serial`, `product`, `connection`, `capabilities`, `queue_depth` and `observed`. `product` can be empty; capabilities can be `[]`. `queue_depth` is a nonnegative integer, bounded by the runtime's queue limit, at most 1,024. `firmware` is an integer omitted when unknown. `active_job` is omitted when there is no active Job. `observed` is `null` until an observation is available, otherwise `{led1,led2,sampled_at}`. The two colors are raw device RGB values; the timestamp says when they were sampled. |
| Color | Always `{name,color}`; `color` is canonical lowercase Hex6. Saving an alias freezes its resolved value, not a live reference. |
| Pattern summary | Always `id`; `title` is omitted when empty. GET list returns summaries only. |
| Complete Pattern | Always `id` and normalized `sequence`; `title` is omitted when empty. An omitted title on PUT clears the previous title. |
| TransportMetric | Always `serial`, `operation`, `calls`, `attempts`, `retries`, `failures`. The counters are unsigned 64-bit JSON integers. `calls` counts logical SDK operations, `attempts` includes first attempts, `retries` counts additional attempts, and `failures` counts terminally failed operations. Optional `last_error` is historical and may describe an operation that later recovered. Counters accumulate for the current driver's lifetime. |

Device connection can be `connecting`, `online`, `offline`, `busy`, `error`, `closing` or `closed`. During interval playback the worker defers periodic RGB queries to preserve scheduling, so cached values may predate the Job. A cached RGB value or successful final readback does not measure physical light, smoothness or camera-visible color. Use optical observation separately.

### HTTP errors and uncertain results

An HTTP error is `{"error":{"code":"...","message":"..."}}`. Invalid Action compilation can also include `error.field`, such as `action.color` or `action.colors[1]`. That field is optional; Sequence and other validation errors can describe the location only in `message`. Use status and `code` for handling; human-readable messages are not stable identifiers.

| Status | `error.code` | Current cause / handling |
| --- | --- | --- |
| `400` | `invalid_request` | Invalid JSON syntax or shape, unknown/duplicate/null fields, invalid identifier/color/timing, body/query where forbidden, missing required input, or a read-only runtime rejecting execution. Missing color aliases also use this code. |
| `400` | `invalid_json` | An error while reading the HTTP request body. Ordinary JSON decoder/validation failures on these v1 body routes use `invalid_request`. |
| `401` | `unauthorized` | Supply the configured Bearer token for the listener. The response includes `WWW-Authenticate: Bearer`. |
| `403` | `local_only` | The local listener rejected the Host or browser Origin. |
| `403` | `invalid_host`, `invalid_origin` | The HTTPS authority or browser Origin does not match the configured remote listener. |
| `404` | `not_found` | Unknown route, configured device, retained Job or saved Pattern. Expired/evicted Jobs also return this code; absence does not prove they never ran. |
| `405` | `method_not_allowed` | Unsupported method. `Allow` lists the route's supported method(s); HEAD is not an implicit GET. |
| `409` | `job_conflict` | Retained ID is bound to a different device, policy or author input. Query the original ID; do not invent a new ID to retry uncertain work. |
| `409` | `job_target_mismatch` | The cancellation serial differs from the retained Job's accepted serial. The Job remains unchanged. |
| `409` | `device_busy` | The selected device already has work under the default policy, or exclusive maintenance prevents playback. |
| `409` | `queue_full` | All waiting slots on this serial are occupied. The submitted Job was rejected and active playback continues. |
| `409` | `preemption_pending` | The previous handover is still pending on this serial. Even if the urgent Job was cancelled before it ran, the interrupted Job must finish cleanup. |
| `413` | `body_too_large` | HTTP body exceeds 1 MiB. A smaller ColorInput or compiled-Pattern limit violation instead uses `400 invalid_request`. |
| `415` | `json_required` | Missing, malformed or non-`application/json` Content-Type on a body-bearing operation. |
| `422` | `unsupported_capability` | Submission needs capabilities absent from the device's cached profile. |
| `423` | `playback_suppressed` | Persistent Playback mode or active temporary override suppresses a new daemon-managed request. No Job or hardware command is created; retry explicitly after Playback becomes allowed. |
| `429` | `library_capacity` | Library record count exceeds its limit, or adding a new color/Pattern would exceed capacity. Replacing an existing record at capacity is allowed. |
| `501` | `flash_reset_unsupported` | The service does not implement Flash reset. A daemon predating this route returns `404 not_found`. |
| `502` | `flash_staging_failed` | The `result` field contains the RAM progress. A failed RAM write may have changed the next row. The daemon did not send the Flash save command. |
| `502` | `flash_unconfirmed` | The `result` field contains the fully staged and verified RAM counts. The Flash save was attempted once and may have succeeded. Verify after a cold power cycle. |
| `503` | `flash_outcome_unknown` | The request ended before the result was available. Do not resend automatically. |
| `503` | `unavailable` | Runtime closed/offline, sequence execution unsupported by the service, request context ended, or local library unavailable/unreadable/unsafe/locked. |
| `400` | `target_required` | Implicit request with multiple managed devices and no default or trigger binding. |
| `404` | `trigger_not_found` / `device_not_managed` | An unknown trigger or a routed target outside the managed set. |
| `503` | `device_offline` / `invalid_trigger_config` | The routed target is unavailable for execution, or the current trigger file fails validation. |
| `500` | `internal_error` | Unexpected synchronous service failure. Record the response and original identifiers before deciding what to do next. |

HTTP errors concern request handling or admission. An accepted Job can later fail because of native I/O, scheduling or cleanup; GET still returns `200` with `status: "failed"` and Job `error`. Do not treat every `200` as playback success, or every transport failure as rejection.

If a submission times out, disconnects or loses its response, retain the original pre-generated ID and query it. Do not automatically POST again, allocate another ID, or switch to direct USB. A missing record after restart, expiry or eviction leaves the outcome unknown. Omitting `id` is convenient, but if that first response is lost the caller may not know the generated ID. There is no endpoint to list retained Jobs.

Library PUT also has an uncertain-result boundary: replacement may have completed before a later filesystem error or response loss. Read the Pattern by its original ID, or inspect the color list / resolve its `@name`, before deciding on another PUT. There is no dedicated commit-uncertainty code or revision precondition in this v1 library; another writer can replace the current value.

A request deadline bounds the caller's wait, not a synchronous native call already in progress. The worker retains its native ownership while it remains alive and the call is outstanding. Existing transport retries can repeat a fade write; Job-ID deduplication is admission control, not a guarantee of exactly-once physical updates. A process exit or native crash can break the connection outside this JSON error contract, and a restarted daemon has no previous in-memory Job records.

## CLI connection policy

`nb1 doctor` and `nb1 control` both use the selected profile’s loopback listener and local token file. When setting `--endpoint` explicitly, supply `--token-file` for a daemon that requires authentication.

The agreed default for `nb1 control` is to report that the daemon is unavailable and let the user explicitly choose to start a daemon or use direct access. It must not start a daemon or fall back to USB automatically. Starting `nb1 server` does not install a system service.

For an explicit foreground run without HTTP, use the same Action, Sequence or saved Pattern input:

```sh
nb1 control --direct run DEVICE_SERIAL action.json
nb1 control --direct run DEVICE_SERIAL action.json --timeout 2m
```

Direct mode is available only for `run`. It always waits for completion; no daemon or installed service is required. A serial must come from the argument, `--device`, `NB1_DEVICE` or profile `device`. Direct mode does not discover a default device. It validates the input and resolves local colors and Patterns before opening the device, then uses the same compiler and execution core as the daemon. The native ownership lock rejects a second controller while a daemon or another process owns that device.

Each invocation is a new playback with a process-local Job ID. `--id` and `--endpoint` are rejected in direct mode. The Job cannot be queried or deduplicated by a later command. Without an explicit `--timeout`, a valid finite Sequence runs to completion. An explicit timeout or Ctrl-C requests cancellation, followed by a separate bounded cleanup wait, defaulting to ten seconds. Successful `hold` completion releases the handle without adding an off command.

Output has `mode: "direct"`, the Job when created, and `engine_closed`. That boolean reports confirmed engine teardown, not playback success or an optical observation. Check the Job status and command result separately. If the cleanup wait expires, the command reports an unknown device state; a wait deadline does not cancel a native call. The engine does not proactively release its handle or device lease while native I/O is outstanding. Process termination and native crashes are separate limits, and bounded command exit does not prove device cleanup.

On macOS and Linux, install the current user's login service using the running executable:

```sh
nb1 service install --devices DEVICE_SERIAL --start
```

Omitting `--binary` selects the current process's executable through the operating system. It does not search PATH for another installation. An explicit `--binary /absolute/path/to/nb1` overrides that selection. The native manager validates the file and resolves symlinks before saving the configuration. Without `--start`, installation enables login loading without requesting immediate startup.

Service installation resolves devices and listen address from its flags and selected profile. It records the actual configuration file's absolute path when a file is selected, and stores device/listen values as explicit startup arguments. Those arguments keep the installed device selection and address stable when the profile is edited. macOS/Linux managed services also record the selected XDG root in their controlled startup environment, keeping the default library stable across login environments. Library and Job-cache settings are read from the profile on restart. Update the managed service configuration explicitly when changing its device list or listen address.

Cross-platform `service render` still requires an explicit target `--binary` path. Windows service installation remains unsupported. Homebrew builds select the validated stable `opt/nb1/bin/nb1` entry by default; upgrading a package does not restart the running daemon. An explicit `--binary` path remains fixed and must stay installed. See the [package lifecycle](../packaging/homebrew/README.md#upgrades-and-service-paths) for the distinct upgrade and rollback contract.

## Job IDs and deduplication

An omitted or empty `id` generates `j_` followed by ten random Crockford Base32 characters. Custom IDs accept 1–64 ASCII letters, digits, hyphens and underscores. The CLI generates its ID before submission so it can report that ID when a response is lost.

The daemon keeps each active Job. Terminal Jobs use a configurable soft TTL measured from terminal completion, defaulting to thirty minutes. LRU pressure or a daemon restart can remove records sooner. Job lookups, matching duplicate submissions and terminal cancellation queries update their LRU order while leaving the original expiration time intact. A duplicate ID with the same requested target, policy and JSON input returns the existing Job with HTTP 200. Omitted policy and explicit `reject` are equivalent. A different input, target or policy returns HTTP 409. Input identity ignores object-key ordering and preserves array order and number spelling. It compares author input, not just the compiled result: omitting an Action or Sequence default versus supplying it, changing a color name's case or switching to an equivalent Hex value can therefore conflict even when the resulting light would be the same.

The terminal cache defaults to 16,384 Jobs. Set its positive capacity with profile `jobs.terminal_limit` or server `--job-cache-size`, and set its positive TTL with `jobs.terminal_ttl` or `--job-cache-ttl`. Explicit server flags override profile values. Restart the daemon to apply changes. When the selected limit is exceeded, the least recently used terminal record is evicted. Active Jobs stay pinned and release their execution plans when they become terminal. Device ownership and per-Sequence limits govern new execution. Cache capacity does not reject new Jobs.

Deduplication applies while the original record is retained. After expiration or eviction, submitting the same ID can start a new Job. The records belong to the current daemon process's memory. The default thirty-minute TTL is an upper retention bound, not a guaranteed deduplication window or exactly-once execution guarantee.

## Local colors and Patterns

The daemon selects its library from `--library-dir`, `NB1_LIBRARY_DIR`, profile `library_dir`, or the stable per-user `nb1/library` default, in that order. Colors and Patterns are already stored there. A custom `--config` path alone does not relocate the library. Reads return saved records or empty lists without creating a missing directory. An unconfigured or unreadable library does not prevent plain Sequence or non-alias Action compilation; operations that need the library return `503 unavailable`.

A write creates the directories and atomically replaces one complete record; it is not a partial update. Omitted `title` clears the old title. The library supports 256 named colors and 128 Patterns, with serialized records up to 1 MiB, including formatting, and titles up to 256 Unicode code points. Replacing an existing record remains possible at the count limit. Pattern IDs preserve case, including on case-insensitive filesystems. Lists fail as a whole if a record cannot be read; they do not return silent partial results. There are currently no library delete, revision or compare-and-swap operations.

Cooperating writers serialize saves. Lock contention waits up to about two seconds before `503 unavailable`; this does not bound all filesystem I/O. Concurrent successful saves can replace each other's values. The uncertain-write recovery rule above still applies after an error response.

```sh
nb1 control colors set status-ok lime
nb1 control colors list
nb1 control patterns save gentle-pulse action.json --title "Gentle pulse"
nb1 control patterns get gentle-pulse
nb1 control patterns list
```

Pattern saving fixes the resolved Sequence. Updating a color or Pattern affects new Jobs. Repeated submission of an accepted Job returns that Job before reading the library, including when its referenced record is updated or temporarily unavailable.

## Initial delivery scope

Physical-device evidence covers the recorded macOS 27.2 on arm64 / blink(1) MK2 / firmware 204 combinations. Release artifacts for other operating systems and architectures list their actual build and software evidence separately. Neither a software CI result nor an artifact filename establishes physical USB, MK3, reboot or nonvolatile-storage qualification.

Existing recovered I/O retries remain a documented limitation. A tagged source or binary release does not expand the physical-device evidence. The [release installation guide](install.md) describes the actual downloads; development candidates retain their separate source and acceptance records.

## Implementation sequence

The source delivery includes the core execution path, local library, HTTP operations above, CLI commands, explicit direct run, embedded Web controls and MCP adapter. Software checks cover the integrated routes, direct lifecycle and Agent workflows. Recorded finite daemon CLI/HTTP checks on macOS 27.2 / MK2 FW204 cover serial and interval playback, Orbit, Job replay, busy rejection, cancellation, final RGB readback and ownership. Other recorded checks cover direct set/hold, explicit timeout and SIGINT cleanup, real stdio MCP preview/submission/Job lookup after session closure, and embedded Web behavior. Those observations retain their exact source and binary identities; they are not automatically requalified by a new release version. DeviceSequence routes remain planned. The [terminology table](api-v1-terminology.md) governs names across those surfaces.

macOS/Linux user-service installation pins `XDG_CONFIG_HOME` to the verified configuration root used for that installation. A different login-manager environment cannot redirect the selected profile or default library. Device locks continue to follow the native OS coordination policy described above. Rendering alone can set the target configuration root with `service render --user-config-root`; it does not grant filesystem access.


## Device Flash reset

In the embedded Debugger, select the lamp by serial, open **Device Flash**, choose a startup preset and press **Reset Flash**. Selecting a preset leaves the lamp untouched. On the command line, `nb1 device reset 20000001` uses Off. Add a preset name to change it, or add `--json` to print the receipt.

| Preset | Stored effect on both LEDs |
| --- | --- |
| `off` (default) | Black in every slot, with a positive duration so the firmware actually plays black. |
| `rainbow` | Eight colors around the color wheel, red through magenta. |
| `starlight` | Brief blue-white, violet and warm glints over a dark blue background. |
| `fireflies` | Yellow-green and amber glows separated by dark rests. |

Off is nb1's default for the saved pattern. The reset preserves factory settings and the host Pattern library. For immediate darkness, use the regular Off action. The legacy direct `write --reset` clears 32 RAM rows before a file write. After a cold start the MK2 firmware can briefly light the lamp before its stored pattern runs. A power-only USB supply lets you observe that pattern without a computer application taking control.

The CLI and Debugger acquire a one-use ticket for each explicit reset. HTTP clients first GET `/v1/devices/{serial}/flash/reset-ticket`, then POST an `application/json` object to `/v1/devices/{serial}/flash/reset` with the same serial and the ticket in the `X-NB1-Flash-Ticket` header. The only optional body field is `preset`; `{}` selects Off. Use the same authorization on both requests when local API authentication is enabled.

```sh
device_url=http://127.0.0.1:5885/v1/devices/20000001/flash
ticket=$(curl -fsS "$device_url/reset-ticket" | jq -er '.ticket') &&
  curl -sS -H "X-NB1-Flash-Ticket: $ticket" -H 'Content-Type: application/json' \
    -d '{"preset":"starlight"}' "$device_url/reset"
```

The ticket expires in 60 seconds and is consumed before device execution. Replaying the POST cannot trigger another save. A `409 flash_ticket_used_or_expired` after a lost response can mean the original operation already ran. Verify the lamp before requesting a fresh ticket.

The daemon reserves the selected idle device. For matched MK2 firmware 204 and 205 it replaces persistent rows 0–15, reads each staged row back, then sends one Flash save. RAM-only rows 16–31 remain available. An active native or host playback needs to finish or stop first. Active portable transport tracing cannot record the complete native operation. MK3 firmware 304 saves startup parameters along with its rows, so this pattern-only operation is unavailable there. Check for the `flash-reset` capability in the device response.

During reset, a recognized transient USB error can repeat the complete playback-state query (`S`) or RAM-row query (`R`), up to three total attempts per query. Transport metrics count these attempts. An unexpected response or a mismatch in the stored color, timing or LED stops verification. The daemon submits each row write and the final Flash save at most once. Independent native inspection still reports each read on its first attempt.

| HTTP result | Meaning and next action |
| --- | --- |
| 200 with `acknowledged` | The save request returned successfully. Power-cycle the lamp to verify retention. |
| 502 `flash_staging_failed` | Staging or its check failed before the Flash save. RAM may contain part of the new image. |
| 502 `flash_unconfirmed` | The device may have persisted the preset despite the transport error. Check after a power cycle before considering another write. |
| 400, 404, 409, 422 or 503 | Invalid request or read-only session, unknown device, device busy, unsupported hardware, or device offline. Read the response's error code and message. |

A receipt identifies the `serial`, `preset`, `firmware` and `status`. The `lines` count is the size of the persistent region. The `staged` and `verified` counts record acknowledged RAM writes and matched readbacks. A 502 response includes this receipt under `result` alongside the API error. A lost HTTP response leaves the outcome unknown. Automatic replay is inappropriate for a Flash save. The ordinary API access rules apply, including a Bearer token if configured.

Firmware references: [MK2 204](https://github.com/todbot/blink1/blob/f4bf437fa016b2975675fecc2ad18fd04c955fa8/hardware/firmware_mk2/main.c), [MK2 205](https://github.com/todbot/blink1/blob/101abe3599c661c4dd4d1204b4d50fb592293143/hardware/firmware_mk2/main.c), [MK3 304](https://github.com/todbot/blink1mk3/blob/ccf04e26726a4a41ef9689653ae12baa73dbc456/firmware/firmware-v30x/main.c).
