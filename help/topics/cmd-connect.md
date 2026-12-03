---
title: /connect
topics: /connect
section: Commands
order: 100
---
# /connect

Opens a connection to a world you have defined, or to any address.

## Usage

```
/connect [-lqxfb] [world]
/connect [-lqxfb] host port
```

## Options

| Option | Meaning |
|---|---|
| `-l` | do not log in automatically this time |
| `-q` | quiet login: hide the first lines the game sends after the login |
| `-x` | use TLS for this connection |
| `-f` | bring the new connection to the front |
| `-b` | keep it in the background |

## Examples

```
/addworld -Ttiny Cave bob swordfish cave.example.org 4201
/connect Cave
```

```
% Trying to connect to Cave: 192.0.2.7 4201.
% Connected to Cave.
```

Other forms:

```
/connect -b Hub                   connect, stay where you are
/connect mud.example.org 4000     no saved world needed
/connect -x secure.example.org 4443
```

## Details

* The world must be defined (see [[/addworld]]) and must not already have a live connection (`socket to Cave already exists`). With no argument, the first world defined is used.
* `/connect host port` makes a temporary world named `(unnamed1)`, `(unnamed2)` and so on. It is forgotten when its connection ends; [[/reconnect]] can still bring it back.
* Connecting happens in the background: `/connect` returns 1 once the attempt has started and 0 if it could not start. Messages follow in the world's window: "Hostname lookup ... in progress", "Trying to connect to ...", then "Connected to ...". A name with several IPv4 addresses is tried address by address. If every attempt fails you get "Unable to connect" (or "Connection to ... failed") and the world stays in [[/listsockets]] as a dead socket.
* **Where it appears.** A connection started from the world in front, or from no world, comes to the front; one started from a background world's trigger or hook stays in the background. `-f` and `-b` override that.
* **After connecting** the `CONNECT` hook runs, and then, when `%login` is on and the world has a character and password, the `LOGIN` hook, which sends the login for the world's type. `-l` skips the login. `-q` hides up to 25 lines of the game's login text, stopping early at a line beginning "Use the WHO command" or the line "### end of messages ###".
* Failures run the `CONFAIL` hook, and `ICONFAIL` for each address that failed while others remain to try. See [[Hooks]].
* **TLS.** The server's certificate is checked (TinyFugue does not check it). A certificate that does not verify, such as a game's self-signed one, is refused with its SHA-256 fingerprint and the commands that accept it: `/worldset world tls=pin` pins it, `tls=insecure` turns checking off. See [[Connecting to a game]], "Certificates".
* In the WaypointMU Client each connection is a tab; in wpmu each world has its own output window.

## Compatibility

TinyFugue-compatible. Connections through `%proxy_host` and connectionless worlds are not supported.

## See also

[[/addworld]], [[/world]], [[/reconnect]], [[/dc]], [[/fg and /bg]], [[/listsockets]], [[/reply and /retry]], [[Connecting to a game]]
