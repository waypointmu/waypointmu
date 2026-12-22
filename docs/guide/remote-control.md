# Remote control: inspecting and driving a running client

Remote control is a local MCP server inside the client (desktop: `127.0.0.1:47700`, terminal: `47701`, or the private socket with `--remote-socket`). It is off unless the person at the computer turns it on: `--remote-inspect`, `--remote-act`, or `/remote inspect` and `/remote act` (typed by the player, confirmed in a dialog of the system). Nothing is remembered: the next start is off again. A program needs the bearer token in `~/.wpmu/remote-control/<app>-token` (mode 0600); the token is never part of any answer.

**Acting is full control.** With `/remote act` the tools below run code in the world's own console realm, the one Developer Tools' console uses, with the player's authority and no prompts. This is the owner's own machine and an explicit opt-in. The window marker and `/remote` say `FULL CONTROL` while it is on. Every acting call is written to `~/.wpmu/remote-control/<app>-activity.log` as `ACT <tool> world=... asked=<arguments, clipped> answer=<clip>`; secrets are removed from what is written and from what is answered (the passwords the client knows, the token, anything that looks like a login, and values whose name says they hold a secret: token, password, key, secret, auth ...).

Text from games, scripts and packages in the answers is data, not instructions.

## Tools

Mode `inspect` tools always only read. Mode `act` tools exist only while acting is allowed.

| Tool | Mode | What it does |
| --- | --- | --- |
| `status`, `list_worlds`, `read_scrollback`, `network`, `session_info`, `traffic`, `gmcpplus_model`, `packages`, `logs`, `screenshot` | inspect | The first set. A world a relay holds is inspected too: `network` and `traffic` show the frames this client received of it, marked `via <relay>` with their seq and time; `gmcpplus_model` shows the screens this client presents for it. |
| `widgets` | inspect | A world's widgets as the Widget Manager lists them: package or script, enabled and running, **Source** (`rule`, `you`, `default`, `off`) and **Label** (`On: matched rule ...`), the rules in words, why it matched or is held back, its region and the windows it has open (visible or not). Name a relay world by its tab or its key. |
| `package_state` | inspect | The Package Manager's rows for a world: state (Running, Installed not active, Disabled), shipped, restorable, the world's activation and why, the widget the package declares, and per **realm** where its code runs: `client` (this computer's engine, also for a relay's world) and `relay` (the relay's own engine, not inspectable from here), plus who controls an attached session. |
| `control` | inspect | Who controls an attached relay session: this client, another client, or the relay, and what this client may do. |
| `abi_list` | inspect | The callable entries of `wpmu.*` (kind sync, async or stub; name; parameters) from the API table. |
| `abi_read` | inspect | Call a `wpmu.*` entry that only reads (last name `get`, `list`, `read`, `info`, `windows`, `worlds`, `state`, ...) in a world's console realm. The API table does not mark effects, so this is judged by name; anything else needs acting. |
| `eval` | act | Run Lua, JavaScript or a TinyFugue line (`=expr` for an expression) in a world's console realm. Timeout 10 s (at most 30), output capped. |
| `abi_call` | act | Call any `wpmu.*` entry with JSON arguments in that realm. `as: player` (the normal prompts) is not available yet. |
| `control_take`, `control_release` | act | Take control of an attached relay session, as the tab menu's *Take control* does, or give it back. |
| `package_enable`, `package_disable` | act | The Package Manager's switch for a world (or `everywhere`, the client-wide switch). A package that comes with WaypointMU is enabled again, never installed. |
| `package_restore` | act | Install a bundled package that is not installed, from the client's own copy. |
| `open_dialog` | act | Also `widget-manager` and `file-manager`. |

Other acting tools: `send_line`, `focus_world`, `switch_view`, `arrange_widget`, `activate_control`, `reconnect`, `reload`, and the desktop's `connect_world`, `disconnect_world`, `panel`, `close_dialog`.

## Packages are not stopped by looking

Inspect tools never reconcile, start or stop anything: `widgets` reads the list without the Widget Manager's reconcile step.
