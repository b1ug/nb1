# nb1 v0.1.5 — Schedule quiet hours for blink(1)

You can now choose when the nb1 daemon accepts new light requests. Existing profiles continue to allow playback at all hours.

## Set a schedule or pause playback

Use a weekly schedule for regular quiet hours. Each day can have one allowed window, including a window that ends the following morning. Choose the system time zone or a named time zone. The [playback guide](https://github.com/b1ug/nb1/blob/v0.1.5/docs/playback-policy.md) includes an example that keeps new requests quiet from 01:00 to 08:00 every day.

Run `nb1 playback status` to check the current policy. To pause new requests for one hour, run `nb1 playback override suppress --for 1h`. To return to the schedule early, run `nb1 playback override clear`. Overrides affect every device managed by the daemon and disappear on restart. Unset `NB1_DEVICE` before changing an override.

Quiet hours apply to new requests. Jobs already running or queued can still play, and a held color can stay on. The daemon returns HTTP 423 with `playback_suppressed` for a suppressed request. It creates no Job and does not replay the request later. The embedded Workbench shows the refusal. Four new MCP tools let clients check status, inspect recent decisions, and set or clear an override.

## Playback and diagnostics

If the host misses a frame deadline, nb1 fails that Job and stops further frame writes. Waiting Jobs can continue after successful off cleanup and readback. This update also improves daemon and MCP version reporting, rejects incomplete diagnostic responses, and avoids redundant log encoding.

## Upgrade and rollback

Back up the current executable, configuration and pattern library. Use matching versions of the CLI, daemon and MCP server. Stop the old daemon before starting its replacement. Restart the daemon after changing the persistent schedule, then check `nb1 playback status`. The direct `nb1 control --direct run` command checks the persistent policy but cannot see daemon overrides. Legacy commands that open USB directly bypass daemon policy.

To roll back to v0.1.4, restore the previous profile before starting the old daemon. v0.1.4 rejects the `playback` configuration section.
