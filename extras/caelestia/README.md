# Caelestia shell widget

A Hackatime tab for the [Caelestia](https://github.com/caelestia-dots/shell) dashboard (Quickshell),
fed by `tock status --json`.

1. copy `HackatimeTab.qml` into the shell's dashboard module
   (usually `/etc/xdg/quickshell/caelestia/modules/dashboard/`, symlinked from
   `~/.config/quickshell/caelestia/modules/dashboard`)
2. in that folder's `Content.qml`, add the tab to `dashboardTabs`:

   ```qml
   {
       component: hackatimeComponent,
       iconName: "timer",
       text: "Hackatime",
       enabled: true
   }
   ```

   and the component next to the others:

   ```qml
   Component {
       id: hackatimeComponent

       HackatimeTab {}
   }
   ```
3. `caelestia shell -r` to reload

The tab runs `tock status --json` on open and every minute while it is visible, so it costs nothing
when the dashboard is closed. It shows today's hours against your `daily_goal_hours`, the ring
percentage, what is left today, your top project and a bar per project.

The widget runs `tock` through `/bin/sh` with `~/.local/bin` prepended to `PATH`, because a
shell started at login often has a minimal `PATH` that does not include it. If your `tock`
lives somewhere else, change that prefix in the two `Process` commands.

A note on `caelestia shell -r`: the `caelestia-shell` package ships its own quickshell build in
`~/.local/share/caelestia-quickshell/bin`. If that directory is not ahead of `/usr/bin` in your
`PATH`, the CLI picks up a different `qs` and reload fails with an "Unrecognized pragma
DefaultEnv" error. Add it to your shell and session `PATH`.
