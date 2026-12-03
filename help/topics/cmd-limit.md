---
title: /limit and /unlimit
topics: /limit, /relimit, /unlimit
section: Commands
order: 100
---
# /limit and /unlimit

Filter the output window so it shows only the lines that match a pattern, for example to read one conversation in a busy room. The lines are hidden, not lost: `/unlimit` brings them back.

## Usage

```
/limit [-v] [-a] [-mstyle] [pattern]
/relimit
/unlimit
```

## Options

| Option | Meaning |
|---|---|
| `-v` | show the lines that do not match instead |
| `-a` | show only lines that have display attributes (hilited, coloured and so on) |
| `-mstyle` | the pattern style: `simple`, `glob` or `regexp` (default `%matching`) |

## Examples

```
/limit *Kite*
/limit -v *has connected*
/limit -mregexp ^(Kite|Bob) (says|whispers)
/unlimit
/relimit
```

## Details

* `/limit` with a pattern or option replaces the current filter of the world in front and redraws its window. If no line in the window matches, the filter is not applied and you get `No lines matched criteria.`
* `/limit` alone changes nothing; it returns 1 if a filter is on and 0 if not. The function form `limit()` does the same test.
* New lines that do not match are hidden as they arrive, too. While a filter is on, the status line's More field shows `LIMIT ON`.
* `/unlimit` turns the filter off and shows everything again. `/relimit` turns the last filter back on (`No previous limit.` if there was none).
* Each world has its own filter. The filter only affects the screen: history, logs and triggers see every line.
* In wpmu, Esc L switches the last filter off and on (see [[keys]]). wpmu filters by the text of each line only, so `-a` finds no lines there.
* The WaypointMU Client keeps the commands, but its window does not filter lines yet, so `/limit` there always reports that no lines matched. Use the window's search instead.
* Return values: 1 for success, 0 for failure.

## Compatibility

TinyFugue-compatible in wpmu, except `-a`. Not supported by the WaypointMU Client's window.

## See also

[[/recall]], [[Patterns]], [[Screen, paging and scrolling]], [[The status line]]
