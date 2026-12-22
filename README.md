# tock

A terminal cockpit for [Hackatime](https://hackatime.hackclub.com): today's clock, project totals,
AI-vs-human splits, a year of activity, and the only thing that actually matters when an event
deadline is coming — **how many hours you still need per day**.

Built in Go with [Bubble Tea](https://github.com/charmbracelet/bubbletea), so it is one static
binary, starts instantly, and works with the mouse in Kitty, Ghostty, WezTerm, tmux and anything
else that speaks xterm.

```
tock
```

```
 ▚ tock  your name                                     ● TODAY 4h 12m   ⚡ 22 day streak
  ◷ 16 Dec – 22 Dec (7d)   AI: all   ◆ payaki
  ◈ Overview  ▤ Projects  ▦ Calendar  ◷ Plan  ✦ AI
```

![overview](docs/overview.png)

![crates](docs/crates.png)

## Install

```sh
./install.sh          # builds with go, installs to ~/.local/bin, adds fish completions
```

or by hand:

```sh
go build -o ~/.local/bin/tock ./cmd/tock
cp completions/tock.fish ~/.config/fish/completions/
```

`tock` never writes to `~/.wakatime.cfg`, `~/.wakatime/` or any Hackatime config. It reads the API
key from, in order:

1. `$HACKATIME_API_KEY`
2. `~/.wakatime.cfg` (or `$WAKATIME_HOME/.wakatime.cfg`)
3. `~/.config/hackatime-desktop/config.json`

Run `tock doctor` to see which one it picked.

## The idea

Events like Payaki want one number across several projects: hours built, hours left, hours per
day. So tock treats your projects as ingredients:

* **Escape** clears every filter and counts all projects.
* **space** on a project adds it to the running total — the header, trend and plan all follow it.
* **g** saves that selection as a named **group** (`payaki`, `hackclub`, whatever) and switches
  between groups with one keystroke.
* **p** sets a **goal**: `100 by dec 31`, and tock answers *hours left, hours needed per day,
  whether your current pace gets there, and a day-by-day schedule*.

```
╭─ GOAL ───────────────────────────────────────────── draft · press p ─╮
│ 28.7h / 100h    ON TRACK                                            │
│ ███████████░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░  29%                  │
│ LEFT 71.3h   NEED 2.3h/day   DAYS 31 of 31                          │
│ PACE 4.1h/day  ·  100% of days active @ 4.1h                        │
│ ✓ 55.9h of slack before 21 Jan                                      │
╰─────────────────────────────────────────────────────────────────────╯
```

The schedule weights days by when you actually work — weekends heavier if that is how you roll —
and `@5` limits the plan to five days a week so rest days are not counted as zero-hour days.

## Views

| key | view | what it is for |
| --- | --- | --- |
| `t` | *all time* | jump the range to everything the account has ever tracked |
| `,` | **Settings** | daily goal, what the app opens on, timezone, crates and plan in one sheet |
| `1` | **Overview** | today's clock as block digits against your daily goal, the range trend, project allocation with the AI slice shaded, year heatmap |
| `2` | **Projects** | sortable table (`s`), search (`/`), `o` for every project you have ever tracked, detail panel with languages, editors and per-day trend |
| `3` | **Crates** | buckets of projects that count as one number — share bar, per-crate goal progress, members |
| `4` | **Calendar** | two-month heat calendar, click any day for its projects, `enter` sets the range to that day |
| `5` | **Plan** | goal maths, burndown against an ideal pace, suggested per-day hours, saved goals |
| `6` | **AI** | AI vs human split per project, models used, tokens in/out, Lapse-agent time |
| `7` | **Sessions** | your hours folded into stretches of work, with the AI slice and intensity per session |

## Crates

A crate is a named bucket of projects — the thing you actually work on, which rarely fits in one
Hackatime project. A crate's hours are the sum of its members, and it works everywhere a project
does: `-c payaki` on the command line, or the crate's line in every view.

Press `3` for the crates tab:

- `n` makes a crate, type a name, then tick the projects it holds (`space`), filter by typing, `enter` saves
- `m` edits the members of the selected crate, `e` renames it, `x` deletes it (`y` confirms)
- `enter` on a crate makes it the active filter, so the rest of the app only counts its projects
- the strip along the top shows how much of the window lives in crates and which slices are unclaimed

The crate's panel shows the combined hours, its AI slice, progress against a saved goal, a per-day
histogram and each member's contribution, so a crate that is 90% one project is obvious.

Crates are the same object the config file calls `[[groups]]`; `tock groups` still works.

`a` cycles the time filter: **all → human only → AI only**. Every number in every view follows it,
so "how much did *I* actually write" is one keypress.

## Every project

Hackatime only tells you about projects that have time inside the window you ask for, so a project you
last touched in July vanishes when you look at last week. tock walks your summaries back in 366-day
chunks at startup and keeps a catalog of every project you have ever tracked, with all-time hours and
the last day it moved.

- `o` in the Projects tab switches between the window and the whole catalog; catalog-only rows are
  dimmed, show their lifetime hours and their last active day
- the crate picker always lists the whole catalog, so you can bucket a project you have not touched
  this week and it will still count its lifetime hours when the range covers them
- the walk stops after two empty chunks and the chunks are cached on disk, so repeat loads are free

![every project](docs/catalog.png)

## Ranges

`t` jumps straight to all time — every hour the account has ever tracked, clamped to the first day
you actually have data so it does not walk a decade of empty days. `r` opens the range prompt. Type
what you mean:

```
today       7d        30d        this week      last month
2026-06-10..2026-06-11          dec 15 - dec 21
since jul 1                    all time
```

Every view follows the range, so `t` then `2` is the lifetime leaderboard and `t` then `5` is goal
maths measured against everything you have ever done.

## Mouse

Click a tab, click a project to add it to the total, scroll lists, click a calendar day, click a
preset in the range sheet. `?` shows the full key map.

## Command line

Everything in the TUI is also scriptable, which is handy when you want an agent to fetch hours
instead of asking it to guess:

```sh
tock today                                   # today, one line
tock status                                  # today + goal, for status bars
tock status --json                           # {"today":"1h 48m","percent":"45%",...}
tock goal 6                                  # set the daily goal (5.5, 6h, 240m all work)
tock goal                                    # read it back
tock hours 7d                                # range summary
tock projects "this month"                   # per-project table
tock hours 30d --group payaki --json         # machine readable
tock plan --target 100 --by 2026-12-31       # goal maths
tock plan --group payaki --json
tock export 30d                              # tock-<from>_<to>.{json,csv}
tock crates add payaki hct,lyris,milkshift   # saved crates
tock crates                                  # list crates and their members
tock sessions 7d                             # work sessions, breaks folded out
tock report                                  # last week as markdown, ready to paste
tock sessions 7d                             # work sessions, breaks folded out
tock report                                  # last week as markdown, ready to paste
tock catalog                                 # every project, all-time hours
tock catalog --json                          # same, machine readable
tock doctor                                  # key source, account, API health
```

`--crate` / `-c` picks a crate wherever `--group` / `-g` does. `--ai` / `--human` mirror the TUI filter, `--no-cache` forces a refetch. Piped output prints the
summary instead of opening the TUI.

## Sessions

Hours hide how the time happened. `tock sessions` folds your heartbeats into stretches of work — a
session ends when you stop for more than 20 minutes — and reports both the wall clock and the tracked
time inside it:

```
  SESSION                 LENGTH  PROJECTS
  21 Dec 22:41-23:58      1h 17m  hct 1h 17m
  21 Dec 20:12-21:04        52m  hct 30m · casinc 22m
  21 Dec 18:30-19:48      1h 18m  taiyaki-build 1h 18m

  49h 49m at the desk across 40 sessions · 31h 27m of heartbeats inside it
  longest 6h 38m · median 28m
```

That gap between "at the desk" and "tracked" is the honest picture of a week: the rest is breaks
that were too long to count, or editors that stopped sending heartbeats.

![sessions](docs/sessions.png)

## Weekly report

```sh
tock report            # last week
tock report 30d        # any range
```

```
**14 Dec – 20 Dec (7d)** · tock week

- **31h 32m** tracked across 14 projects
- ai wrote **39m** (2%), i wrote 30h 53m
- active **7 of 7 days** · best day 6h 42m · streak 22
- projects: hct 13h 49m · type-shit 9h 28m · casinc 3h 40m
- crates: taiyaki 30h 42m
- 0 of 7 days over the 9h goal
```

Totals are the sum of your projects, so a crate can never count more than the week it sits in.
Hackatime's own grand total can come out a little lower, because its stats endpoint drops projects
that its daily summaries still count — `tock doctor` shows both.

## Sessions

Hours hide how the time happened. `tock sessions` folds your heartbeats into stretches of work — a
session ends when you stop for more than 20 minutes — and reports both the wall clock and the tracked
time inside it:

```
  SESSION                 LENGTH  PROJECTS
  21 Dec 22:41-23:58      1h 17m  hct 1h 17m
  21 Dec 20:12-21:04        52m  hct 30m · casinc 22m
  21 Dec 18:30-19:48      1h 18m  taiyaki-build 1h 18m

  49h 49m at the desk across 40 sessions · 31h 27m of heartbeats inside it
  longest 6h 38m · median 28m
```

That gap between "at the desk" and "tracked" is the honest picture of a week: the rest is breaks
that were too long to count, or editors that stopped sending heartbeats.

![sessions](docs/sessions.png)

## Weekly report

```sh
tock report            # last week
tock report 30d        # any range
```

```
**14 Dec - 20 Dec (7d)** . tock week

- **31h 32m** tracked across 14 projects
- ai wrote **39m** (2%), i wrote 30h 53m
- active **7 of 7 days** . best day 6h 42m . streak 22
- projects: hct 13h 49m . type-shit 9h 28m . casinc 3h 40m
- crates: taiyaki 30h 42m
- 0 of 7 days over the 9h goal
```

Totals are the sum of your projects, so a crate can never count more than the week it sits in.
Hackatime's own grand total can come out a little lower, because its stats endpoint drops projects
that its daily summaries still count - `tock doctor` reports both.

## Status bar

`tock status` is built for a bar, prompt or shell statusline: one line, no layout, exit 1 on failure.

```sh
1h 48m  ·  45% of 4h
```

`tock status --json` gives the same as data — `today`, `today_hours`, `goal_hours`, `progress`,
`percent`, `updated` and today's top `projects` — in about 15ms from cache, so a widget can poll it
every minute without waking the network each time.

## Daily goal

One number sets the whole app's sense of "on track": `daily_goal_hours` in the config file, which the
Overview ring, the Caelestia widget and `tock status` all read.

```sh
tock goal 6        # 5.5, 6h, 90m and 1h30 all parse
tock goal          # 6h
```

In the TUI, `p` opens the plan sheet: type `100h by 2027-03-01` and press enter — it saves the goal
and moves you to the burndown. `s` in the plan tab re-saves after tweaks, and the panel header says
`unsaved` whenever what you are looking at is not what is on disk.

## Config

Everything above is also editable in the app: `,` opens a settings sheet where `←`/`→` steps the
daily goal, `enter` types it, and the other rows jump to the crates and plan tabs. Nothing else needs
the file.

`~/.config/tock/config.toml` holds crates, goals and the daily goal:

```toml
daily_goal_hours = 4
timezone = "Asia/Kolkata"
start_range = "7d"          # what tock opens on; "all time" is allowed

[[groups]]
name = "payaki"
projects = ["hct", "milkshift", "casinc"]

[[goals]]
name = "payaki"
projects = ["hct", "milkshift", "casinc"]
target_hours = 100
deadline = "2026-12-31"
days_per_week = 6
```

The TUI writes this file when you save a crate (`3`, then `n`) or a goal (`s` in Plan).

## How the numbers are made

Hackatime's own day summaries and stats endpoints are authoritative for hours. Heartbeats are
fetched for the AI split, models and tokens; a gap between two heartbeats in the same project
counts at most 120 seconds, which is the same rule Hackatime uses. Responses are cached under
`~/.cache/tock` — finished days forever, today's slice for 45 seconds.

## Developing

```sh
go test ./...     # parser, aggregation, plan maths, layout and colour tests
go test -race ./...
go vet ./...
```

### Sanity checks

Three scripts drive the real binary the way a person would, so a change can be checked
beyond the unit tests. Each one uses a throwaway config and never touches `~/.config/tock`.

```sh
go build -o /tmp/tock .                            # or ./install.sh
export TOCK_BIN=/tmp/tock

python3 scripts/sanity/tour.py                     # every key and tab: no panic, no stray config writes
scripts/sanity/cli.sh                              # every command plus --json validity
scripts/sanity/flow.sh                             # settings, plan and crate flows, re-read from config.toml
```

`tour.py` and `flow.sh` run the TUI inside a pty (`scripts/sanity/drive.py` sends the keys);
they need a working Hackatime key because the dashboard really does fetch data.
