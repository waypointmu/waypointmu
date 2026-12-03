---
title: Connecting to a game
topics: connecting, connect-to-world, login, autologin, tls, ssl connections
section: Start here
order: 50
---
# Connecting to a game

To play, you connect to a game's host and port. You can do that once, or save the game as a [[world|Worlds]] and connect to it by
name, with the client logging you in.

## The quickest way

```
/connect game.example.org 4201
```

This opens a connection without saving anything. The game's greeting appears and you can log in by typing. The client forgets this
temporary world when the connection is gone (in the WaypointMU Client the tab stays until you close it).

In the WaypointMU Client, **Quick connect** (Cmd-N on macOS, Ctrl-Shift-N elsewhere) asks for the host, port, TLS and an optional
character and password. A good game to try is `startrekkin.net`, port `1701`.

## Save a world and connect by name

```
/addworld mygame Alice secret game.example.org 4201
/connect mygame
/saveworld
```

With a character and password in the world, the client logs in for you as soon as it connects. `/saveworld` keeps the world for next
time; see [[Worlds]]. In the WaypointMU Client you can do the same in the world manager (Ctrl-O, Cmd-O on macOS) and connect with a
double-click.

From a shell, wpmu connects as it starts:

```
wpmu mygame                    a saved world
wpmu game.example.org 4201     a host and port
wpmu -n                        start without connecting
```

wpmu connects only when you name a world or an address; `-n` stops even that.

## Logging in

When the world has a character and a password, the client logs in after it connects. How depends on the world's type:

| type | what is sent |
|---|---|
| none, or `tiny` | `connect <character> <password>` (a name or password with a blank in it is put in double quotes) |
| `lp`, `lpp`, `diku`, `aber` | the character, then the password, each on its own line |
| `telnet` | nothing: you log in yourself |

The login is done by `LOGIN` hooks in the library, so you can write your own for a game that wants something else. See [[Hooks]] and
[[/addtiny and the other world shortcuts]].

The WaypointMU Client also has a **login template** in the world manager: the lines to send, with `{name}` and `{password}` filled
in, a short pause between lines. For example:

```
{name}
{password}
```

To connect without logging in, use `/connect -l`. `/connect -q` logs in quietly: it hides the first lines the game sends while you
log in. In wpmu, `-l` and `-q` on the command line do the same for the world you name there.

## Encrypted connections (TLS)

Many games offer an encrypted port as well as a plain one. Give the world the `x` flag, or connect with `-x`:

```
/addworld -x mygame game.example.org 4202
/connect -x game.example.org 4202
```

The two clients check the game's certificate differently:

* **wpmu does not check the certificate.** The connection is encrypted, but wpmu does not verify that the other end is really the
  game.
* **The WaypointMU Client checks it strictly.** For a game with a self-signed certificate, tick **Skip certificate verification**
  in the world manager. That removes the protection against someone pretending to be the game, so do it only for games you trust.

Choosing TLS on a port that speaks plain text, or the reverse, gives an error or silence: try the other setting.

## While connecting

The client prints what it is trying, then `Connected to mygame.` and the game's text. If the host name cannot be found, or the game
refuses the connection, the message appears in that world's window and the window stays so you can read it. A name with several IPv4
addresses is tried address by address; IPv6 addresses are used when the name has no IPv4 one.

When the game asks for a password and turns echo off, the client hides what you type: wpmu stops showing it, and the WaypointMU Client
turns the input line into a masked field. Lines that look like logins or password changes (`connect name password`, `@password ...`)
are not kept in the WaypointMU Client's history.

The client also speaks the telnet extensions games use: window size, terminal type, character set, end-of-prompt marks, compression
(MCCP version 2) and the data channels GMCP, MSDP and MSSP. See [[Telnet and game protocols]].

## Connection options

| option | what it does |
|---|---|
| `/connect -x` | use TLS |
| `/connect -l` | do not log in automatically |
| `/connect -q` | log in quietly |
| `/connect -b` | connect in the background and keep the current world in front |

[[/connect]] has the full syntax, and [[Connecting through a proxy]] covers firewalls and proxies.

## Text encoding

Games send text as UTF-8 or, if they are older, often as Latin-1. In the WaypointMU Client each world has an **Encoding** field (UTF-8
by default); if accented letters look garbled, set it to Latin-1. See [[Characters and encodings]].

## After the connection

`CONNECT` hooks run when a connection opens; put the things you want done in every game there (see [[Hooks]]). When the connection
ends, the window or tab stays, and [[/reconnect]] connects again at the same address. See [[Worlds]] for working with several
connections at once.

See also: [[/connect]], [[/addworld]], [[Worlds]], [[Troubleshooting]].
