# TinyFugue manual coverage

Every topic name of TinyFugue's manual (the `tf-help` file in the tf-lib library, which /help no longer reads), and the topic of ours that `/help <name>` now shows. Generated from `tf-manual-topics.txt` and the topics' names; the tests check that every name still finds a topic. Names marked **client** are answered by each client's own topic of that name (`help.ClientTopics`).

| TinyFugue manual name | Our topic | Section |
|---|---|---|
| `/addworld` | /addworld | Commands |
| `addworld()` | World and connection functions | Functions |
| `/addtiny` | /addtiny and the other world shortcuts | Commands |
| `/addlp` | /addtiny and the other world shortcuts | Commands |
| `/addlpp` | /addtiny and the other world shortcuts | Commands |
| `/adddiku` | /addtiny and the other world shortcuts | Commands |
| `/addtelnet` | /addtiny and the other world shortcuts | Commands |
| `/alias` | Aliases | Library |
| `/unalias` | Aliases | Library |
| `/at` | Running commands at a time | Library |
| `/bamf` | Setting shortcuts | Commands |
| `/beep` | /beep | Commands |
| `/bind` | /bind and /unbind | Commands |
| `/break` | /break | Commands |
| `/cat` | /cat | Commands |
| `/changes` | Other library files | Library |
| `completion` | Word completion | Library |
| `/complete` | Word completion | Library |
| `/connect` | /connect | Commands |
| `disconnect` | /dc | Commands |
| `close` | /dc | Commands |
| `/dc` | /dc | Commands |
| `/def` | /def | Commands |
| `/dokey` | /dokey | Commands |
| `/echo` | /echo | Commands |
| `/_echo` | /echo | Commands |
| `echo()` | Matching and evaluation functions | Functions |
| `/edit` | /edit | Commands |
| `/escape` | /escape | Commands |
| `/not` | /not | Commands |
| `/eval` | /eval | Commands |
| `eval` | /eval | Commands |
| `eval()` | Matching and evaluation functions | Functions |
| `/exit` | /exit | Commands |
| `/export` | /set and /unset | Commands |
| `/expr` | /expr | Commands |
| `/features` | /features | Commands |
| `/bg` | /fg and /bg | Commands |
| `/fg` | /fg and /bg | Commands |
| `finger.tf` | Who lists and finger | Library |
| `/finger` | Who lists and finger | Library |
| `/for` | /for | Commands |
| `ftime` | Time functions | Functions |
| `ftime()` | Time functions | Functions |
| `/gag` | /gag and /nogag | Commands |
| `download` | File transfer | Library |
| `/getfile_MUCK` | File transfer | Library |
| `/getfile_LP` | File transfer | Library |
| `/getfile_UNIX` | File transfer | Library |
| `/getfile` | File transfer | Library |
| `/grab` | /input and /grab | Commands |
| `oldgrep` | Text utilities | Library |
| `grep.tf` | Text utilities | Library |
| `/man` | /help | Commands |
| `/help` | /help | Commands |
| `/highlight` | /hilite and /nohilite | Commands |
| `/hilite` | /hilite and /nohilite | Commands |
| `/histsize` | /histsize | Commands |
| `/hook` | /hook | Commands |
| `/if` | /if | Commands |
| `/then` | /if | Commands |
| `/elseif` | /if | Commands |
| `/else` | /if | Commands |
| `/endif` | /if | Commands |
| `builtins` | Command reference | Commands |
| `commands` | Command reference | Commands |
| `index` | Using the help | Start here |
| `/input` | /input and /grab | Commands |
| `/ismacro` | /ismacro and /isvar | Commands |
| `/isvar` | /ismacro and /isvar | Commands |
| `/kill` | /kill | Commands |
| `/cd` | /lcd, /cd and /pwd | Commands |
| `/pwd` | /lcd, /cd and /pwd | Commands |
| `/lcd` | /lcd, /cd and /pwd | Commands |
| `/let` | /let | Commands |
| `/limit` | /limit and /unlimit | Commands |
| `/relimit` | /limit and /unlimit | Commands |
| `/unlimit` | /limit and /unlimit | Commands |
| `/listbind` | /listdef and the other lists | Commands |
| `/listdef` | /listdef and the other lists | Commands |
| `/listgag` | /listdef and the other lists | Commands |
| `/listhilite` | /listdef and the other lists | Commands |
| `/listhook` | /listdef and the other lists | Commands |
| `/listtrig` | /listdef and the other lists | Commands |
| `/list` | /list | Commands |
| `/car` | List utilities | Library |
| `/cdr` | List utilities | Library |
| `/cadr` | List utilities | Library |
| `/cddr` | List utilities | Library |
| `/caddr` | List utilities | Library |
| `/cdddr` | List utilities | Library |
| `/length` | List utilities | Library |
| `/reverse` | List utilities | Library |
| `/mapcar` | List utilities | Library |
| `/maplist` | List utilities | Library |
| `/remove` | List utilities | Library |
| `/unique` | List utilities | Library |
| `lisp` | List utilities | Library |
| `lisp.tf` | List utilities | Library |
| `list` | List utilities | Library |
| `list commands` | Command reference | Commands |
| `/listsockets` | /listsockets | Commands |
| `/liststreams` | /liststreams | Commands |
| `/listvar` | /listvar | Commands |
| `/listworlds` | /listworlds | Commands |
| `/loadbind` | /load and related | Commands |
| `/loaddef` | /load and related | Commands |
| `/loadgag` | /load and related | Commands |
| `/loadhilite` | /load and related | Commands |
| `/loadtrig` | /load and related | Commands |
| `/loadhook` | /load and related | Commands |
| `/loadworld` | /load and related | Commands |
| `/require` | /load and related | Commands |
| `/loaded` | /load and related | Commands |
| `/load` | /load and related | Commands |
| `%always_echo` | Special variables | Scripting language |
| `always_echo` | Special variables | Scripting language |
| `/localecho` | /localecho | Commands |
| `/log` | /log | Commands |
| `/logme` | /log | Commands |
| `/map` | Mapping and speedwalking | Library |
| `/mark` | Mapping and speedwalking | Library |
| `/path` | Mapping and speedwalking | Library |
| `/revert` | Mapping and speedwalking | Library |
| `/savepath` | Mapping and speedwalking | Library |
| `/unpath` | Mapping and speedwalking | Library |
| `/unmark` | Mapping and speedwalking | Library |
| `/dopath` | Mapping and speedwalking | Library |
| `mapping` | Mapping and speedwalking | Library |
| `scroll` | Screen, paging and scrolling | Scripting language |
| `pager` | Screen, paging and scrolling | Scripting language |
| `--more--` | Screen, paging and scrolling | Scripting language |
| `/more` | Setting shortcuts | Commands |
| `/nogag` | /gag and /nogag | Commands |
| `/nohilite` | /hilite and /nohilite | Commands |
| `/first` | /first, /last, /nth and /rest | Commands |
| `/last` | /first, /last, /nth and /rest | Commands |
| `/nth` | /first, /last, /nth and /rest | Commands |
| `/partial` | /hilite and /nohilite | Commands |
| `paste_prefix` | Special variables | Scripting language |
| `%paste_prefix` | Special variables | Scripting language |
| `/endpaste` | /paste | Commands |
| `/paste` | /paste | Commands |
| `/prompt` | /prompt | Commands |
| `/ps` | /ps | Commands |
| `/purgebind` | /purge and related | Commands |
| `/purgedef` | /purge and related | Commands |
| `/purgedeft` | /purge and related | Commands |
| `/purgegag` | /purge and related | Commands |
| `/purgehilite` | /purge and related | Commands |
| `/purgehook` | /purge and related | Commands |
| `/purgetrig` | /purge and related | Commands |
| `/purge` | /purge and related | Commands |
| `/purgeworld` | /unworld and /purgeworld | Commands |
| `upload` | File transfer | Library |
| `/putfile_MUCK` | File transfer | Library |
| `/putfile_UNIX` | File transfer | Library |
| `/putfile_LP` | File transfer | Library |
| `/putfile` | File transfer | Library |
| `/quit` | /quit | Commands |
| `/quote` | /quote | Commands |
| `/qdef` | Quoting helpers | Library |
| `/qmac` | Quoting helpers | Library |
| `/qworld` | Quoting helpers | Library |
| `/qtf` | Quoting helpers | Library |
| `/qsh` | Quoting helpers | Library |
| `/qmud` | Quoting helpers | Library |
| `quoter` | Quoting helpers | Library |
| `quoter.tf` | Quoting helpers | Library |
| `/recall` | /recall | Commands |
| `/recordline` | /recordline | Commands |
| `delay` | Timers and processes | Scripting language |
| `/repeat` | /repeat | Commands |
| `/replace` | /replace | Commands |
| `security` | Security and permissions | Reference |
| `/restrict` | /restrict | Commands |
| `/result` | /return and /result | Commands |
| `/return` | /return and /result | Commands |
| `/runtime` | /time and /runtime | Commands |
| `mudwho` | Who lists and finger | Library |
| `rwho.tf` | Who lists and finger | Library |
| `/rwho` | Who lists and finger | Library |
| `/savebind` | /save and related | Commands |
| `/savedef` | /save and related | Commands |
| `/savegag` | /save and related | Commands |
| `/savehilite` | /save and related | Commands |
| `/savehook` | /save and related | Commands |
| `/savetrig` | /save and related | Commands |
| `/save` | /save and related | Commands |
| `/saveworld` | /saveworld | Commands |
| `send()` | Matching and evaluation functions | Functions |
| `/send` | /send | Commands |
| `/set` | /set and /unset | Commands |
| `/setenv` | /set and /unset | Commands |
| `/sh` | /sh and /sys | Commands |
| `/shift` | /shift | Commands |
| `/signal` | /signal | Commands |
| `spell` | Spell checking | Library |
| `spelling` | Spell checking | Library |
| `/spell_line` | Spell checking | Library |
| `/split` | /split | Commands |
| `/sub` | Setting shortcuts | Commands |
| `/substitute` | /substitute | Commands |
| `substitute()` | Matching and evaluation functions | Functions |
| `/suspend` | /suspend | Commands |
| `/sys` | /sh and /sys | Commands |
| `/telnet` | /telnet | Commands |
| `/test` | /test | Commands |
| `/textencode` | Other library files | Library |
| `/fgrep` | Text utilities | Library |
| `/grep` | Text utilities | Library |
| `/egrep` | Text utilities | Library |
| `/readfile` | Text utilities | Library |
| `/writefile` | Text utilities | Library |
| `/head` | Text utilities | Library |
| `/wc` | Text utilities | Library |
| `/tee` | Text utilities | Library |
| `/copyio` | Text utilities | Library |
| `/fmt` | Text utilities | Library |
| `/uniq` | Text utilities | Library |
| `/randline` | Text utilities | Library |
| `textutil` | Text utilities | Library |
| `textutil.tf` | Text utilities | Library |
| `/tick` | Tick timers | Library |
| `/tickon` | Tick timers | Library |
| `/tickoff` | Tick timers | Library |
| `/tickset` | Tick timers | Library |
| `/ticksize` | Tick timers | Library |
| `/time` | /time and /runtime | Commands |
| `/toggle` | /toggle | Commands |
| `/tr` | Text utilities | Library |
| `/act` | /trig and its shortcuts | Commands |
| `/trigpc` | /trig and its shortcuts | Commands |
| `/trigp` | /trig and its shortcuts | Commands |
| `/trigc` | /trig and its shortcuts | Commands |
| `/trig` | /trig and its shortcuts | Commands |
| `/trigger` | /trigger | Commands |
| `/false` | /true, /false and /: | Commands |
| `/:` | /true, /false and /: | Commands |
| `/true` | /true, /false and /: | Commands |
| `/unbind` | /bind and /unbind | Commands |
| `/undef` | /undef and related | Commands |
| `/undefn` | /undef and related | Commands |
| `/undeft` | /undef and related | Commands |
| `/unhook` | /undef and related | Commands |
| `/unset` | /set and /unset | Commands |
| `/untrig` | /undef and related | Commands |
| `/unworld` | /unworld and /purgeworld | Commands |
| `/ver` | /version and /ver | Commands |
| `/version` | /version and /ver | Commands |
| `/watchdog` | /watchdog and /watchname | Commands |
| `/watchname` | /watchdog and /watchname | Commands |
| `/while` | /while | Commands |
| `/do` | /while | Commands |
| `/done` | /while | Commands |
| `/world` | /world | Commands |
| `hilites` | Display attributes and colours | Scripting language |
| `gags` | Display attributes and colours | Scripting language |
| `underline` | Display attributes and colours | Scripting language |
| `reverse` | Display attributes and colours | Scripting language |
| `flash` | Display attributes and colours | Scripting language |
| `dim` | Display attributes and colours | Scripting language |
| `bell` | Display attributes and colours | Scripting language |
| `bold` | Display attributes and colours | Scripting language |
| `attrs` | Display attributes and colours | Scripting language |
| `attributes` | Display attributes and colours | Scripting language |
| `display attributes` | Display attributes and colours | Scripting language |
| `attribute` | Display attributes and colours | Scripting language |
| `%catch_ctrls` | Special variables | Scripting language |
| `/color_off` | Other library files | Library |
| `color` | Display attributes and colours | Scripting language |
| `colour` | Display attributes and colours | Scripting language |
| `colours` | Display attributes and colours | Scripting language |
| `256colors` | Display attributes and colours | Scripting language |
| `colors` | Display attributes and colours | Scripting language |
| `copy` | Copyright and licence | About |
| `warranty` | Copyright and licence | About |
| `copying` | Copyright and licence | About |
| `copyright` | Copyright and licence | About |
| `debug` | Debugging scripts | Scripting language |
| `debugger` | Debugging scripts | Scripting language |
| `debugging` | Debugging scripts | Scripting language |
| `syntax` | Lines, commands and statements | Scripting language |
| `body` | How a macro body runs | Scripting language |
| `macro body` | How a macro body runs | Scripting language |
| `reentrance` | How a macro body runs | Scripting language |
| `execution` | How a macro body runs | Scripting language |
| `expansion` | How a macro body runs | Scripting language |
| `evaluation` | How a macro body runs | Scripting language |
| `expnonvis` | Screen, paging and scrolling | Scripting language |
| `expnonvisusal` | Screen, paging and scrolling | Scripting language |
| `experimental non-visual mode` | Screen, paging and scrolling | Scripting language |
| `logic` | Expressions | Scripting language |
| `math` | Expressions | Scripting language |
| `strings` | Expressions | Scripting language |
| `arithmetic` | Expressions | Scripting language |
| `expression` | Expressions | Scripting language |
| `expressions` | Expressions | Scripting language |
| `file` | Files and streams | Scripting language |
| `files` | Files and streams | Scripting language |
| `filenames` | Files and streams | Scripting language |
| `filename expansion` | Files and streams | Scripting language |
| `function` | Functions | Functions |
| `functions` | Functions | Functions |
| `getopts` | Option parsing with getopts() | Scripting language |
| `getopts()` | Option parsing with getopts() | Scripting language |
| `style` | Tips and style | Scripting language |
| `tips` | Tips and style | Scripting language |
| `hints` | Tips and style | Scripting language |
| `history` | History | Scripting language |
| `hook` | Hooks | Scripting language |
| `hooks` | Hooks | Scripting language |
| `topics` | Using the help | Start here |
| `typing` | Welcome to WaypointMU | Start here |
| `user` | Welcome to WaypointMU | Start here |
| `interface` | Welcome to WaypointMU | Start here |
| `intro` | Welcome to WaypointMU | Start here |
| `me` | Welcome to WaypointMU | Start here |
| `newbie` | Welcome to WaypointMU | Start here |
| `tinyfugue` | TinyFugue compatibility | Reference |
| `introduction` | Welcome to WaypointMU | Start here |
| `keys` | client: the client's own "keys" topic | |
| `key` | Key bindings in scripts | Scripting language |
| `kbbind` | Key bindings in scripts | Scripting language |
| `kbfunc` | Key bindings in scripts | Scripting language |
| `kbfunc.tf` | Key bindings in scripts | Scripting language |
| `kbbind.tf` | Key bindings in scripts | Scripting language |
| `keybindings` | Key bindings in scripts | Scripting language |
| `stdlib.tf` | The TinyFugue library | Library |
| `local.tf` | The TinyFugue library | Library |
| `lib` | The TinyFugue library | Library |
| `library` | The TinyFugue library | Library |
| `standard library` | The TinyFugue library | Library |
| `8-bit` | Characters and encodings | Scripting language |
| `8 bit` | Characters and encodings | Scripting language |
| `characters` | Characters and encodings | Scripting language |
| `character set` | Characters and encodings | Scripting language |
| `iso-8859-1` | Characters and encodings | Scripting language |
| `iso-8859` | Characters and encodings | Scripting language |
| `iso 8859` | Characters and encodings | Scripting language |
| `latin1` | Characters and encodings | Scripting language |
| `international` | Characters and encodings | Scripting language |
| `i18n` | Characters and encodings | Scripting language |
| `internationalization` | Characters and encodings | Scripting language |
| `internationalisation` | Characters and encodings | Scripting language |
| `locale` | Characters and encodings | Scripting language |
| `autologin` | Connecting to a game | Start here |
| `login` | Connecting to a game | Start here |
| `macros` | Macros | Scripting language |
| `mail` | Mail checking | Scripting language |
| `mail check` | Mail checking | Scripting language |
| `mail checking` | Mail checking | Scripting language |
| `majordomo` | Reporting a problem | About |
| `listserv` | Reporting a problem | About |
| `mail list` | Reporting a problem | About |
| `mailing list` | Reporting a problem | About |
| `mccpv1` | Telnet and game protocols | Scripting language |
| `mccpv2` | Telnet and game protocols | Scripting language |
| `mccp` | Telnet and game protocols | Scripting language |
| `visual` | Screen, paging and scrolling | Scripting language |
| `visual mode` | Screen, paging and scrolling | Scripting language |
| `nonvisual` | Screen, paging and scrolling | Scripting language |
| `non-visual` | Screen, paging and scrolling | Scripting language |
| `screen` | Screen, paging and scrolling | Scripting language |
| `mode` | Screen, paging and scrolling | Scripting language |
| `-` | Command options | Scripting language |
| `--` | Command options | Scripting language |
| `options` | Command options | Scripting language |
| `patterns` | Patterns | Scripting language |
| `pcre` | Patterns | Scripting language |
| `pcre syntax` | Patterns | Scripting language |
| `priorities` | Priority and fall-through | Scripting language |
| `fallthru` | Priority and fall-through | Scripting language |
| `fall-thru` | Priority and fall-through | Scripting language |
| `selection` | Priority and fall-through | Scripting language |
| `priority` | Priority and fall-through | Scripting language |
| `priority rules` | Priority and fall-through | Scripting language |
| `bug` | Reporting a problem | About |
| `bugs` | Reporting a problem | About |
| `core` | /core and /reboot | Commands |
| `crash` | Reporting a problem | About |
| `error` | Reporting a problem | About |
| `report` | Reporting a problem | About |
| `hawkeye` | Copyright and licence | About |
| `kkeys` | Copyright and licence | About |
| `kenkeys` | Copyright and licence | About |
| `author` | Copyright and licence | About |
| `support` | Reporting a problem | About |
| `problems` | Troubleshooting | Reference |
| `tinyprocesses` | Timers and processes | Scripting language |
| `process` | Timers and processes | Scripting language |
| `proc` | Timers and processes | Scripting language |
| `processes` | Timers and processes | Scripting language |
| `goahead` | Telnet and game protocols | Scripting language |
| `eor` | Telnet and game protocols | Scripting language |
| `end-of-record` | Telnet and game protocols | Scripting language |
| `prompt protocol` | Telnet and game protocols | Scripting language |
| `lp` | Prompts | Scripting language |
| `diku` | Prompts | Scripting language |
| `prompt` | Prompts | Scripting language |
| `prompts` | Prompts | Scripting language |
| `protocol` | Telnet and game protocols | Scripting language |
| `ip` | Telnet and game protocols | Scripting language |
| `ipv4` | Telnet and game protocols | Scripting language |
| `ipv6` | Telnet and game protocols | Scripting language |
| `rfc` | Telnet and game protocols | Scripting language |
| `rfcs` | Telnet and game protocols | Scripting language |
| `protocols` | Telnet and game protocols | Scripting language |
| `ssl` | Telnet and game protocols | Scripting language |
| `firewall` | Connecting through a proxy | Commands |
| `proxy` | Connecting through a proxy | Commands |
| `/proxy_connect` | Connecting through a proxy | Commands |
| `/proxy_command` | Connecting through a proxy | Commands |
| `proxy server` | Connecting through a proxy | Commands |
| `redirection` | Files and streams | Scripting language |
| `scrolling` | Screen, paging and scrolling | Scripting language |
| `scrollback` | Screen, paging and scrolling | Scripting language |
| `windows` | Screen, paging and scrolling | Scripting language |
| `window` | Screen, paging and scrolling | Scripting language |
| `virtual window` | Screen, paging and scrolling | Scripting language |
| `virtual windows` | Screen, paging and scrolling | Scripting language |
| `interrupt` | Signals | Scripting language |
| `hangup` | Signals | Scripting language |
| `sigwinch` | Signals | Scripting language |
| `signals` | Signals | Scripting language |
| `sockets` | Worlds | Start here |
| `flags` | Special variables | Scripting language |
| `globals` | Variables | Scripting language |
| `global variables` | Variables | Scripting language |
| `environment` | Variables | Scripting language |
| `enumerated variable` | Special variables | Scripting language |
| `enumerated variables` | Special variables | Scripting language |
| `special` | Special variables | Scripting language |
| `special variable` | Special variables | Scripting language |
| `special variables` | Special variables | Scripting language |
| `status` | The status line | Scripting language |
| `status fields` | The status line | Scripting language |
| `%status_fields` | The status line | Scripting language |
| `visual bar` | The status line | Scripting language |
| `visual line` | The status line | Scripting language |
| `status bar` | The status line | Scripting language |
| `status_line` | The status line | Scripting language |
| `status line` | The status line | Scripting language |
| `status area` | The status line | Scripting language |
| `subs` | Substitution | Scripting language |
| `substitution` | Substitution | Scripting language |
| `summary` | Substitution | Scripting language |
| `command line` | Startup files | Start here |
| `commandline` | Startup files | Start here |
| `startup` | Startup files | Start here |
| `initialization` | Startup files | Start here |
| `invocation` | Startup files | Start here |
| `tf` | TinyFugue compatibility | Reference |
| `tfout` | Files and streams | Scripting language |
| `tferr` | Files and streams | Scripting language |
| `alert` | Files and streams | Scripting language |
| `streams` | Files and streams | Scripting language |
| `tfio` | Files and streams | Scripting language |
| `config` | Startup files | Start here |
| `configuration` | Startup files | Start here |
| `customization` | Startup files | Start here |
| `customizing` | Startup files | Start here |
| `tfrc` | Startup files | Start here |
| `tinytalk` | Startup files | Start here |
| `.tinytalk` | Startup files | Start here |
| `.tfrc` | Startup files | Start here |
| `timer` | Timers and processes | Scripting language |
| `timing` | Timers and processes | Scripting language |
| `tools` | Editing tools | Library |
| `/reedit` | Editing tools | Library |
| `/edmac` | Editing tools | Library |
| `/edvar` | Editing tools | Library |
| `/edworld` | Editing tools | Library |
| `/name` | Editing tools | Library |
| `/getline` | Editing tools | Library |
| `/xtitle` | Editing tools | Library |
| `xterm` | Editing tools | Library |
| `tools.tf` | Editing tools | Library |
| `triggers` | Triggers | Scripting language |
| `util` | Editing tools | Library |
| `utils` | Editing tools | Library |
| `map` | Mapping and speedwalking | Library |
| `/psh` | Other library files | Library |
| `space_page` | Other library files | Library |
| `/speedwalk` | Mapping and speedwalking | Library |
| `tintin` | TinTin-style commands | Library |
| `/watch` | Other library files | Library |
| `utilities` | Editing tools | Library |
| `variables` | Variables | Scripting language |
| `variable` | Variables | Scripting language |
| `worlds` | Worlds | Start here |
| `/loadlua` | /lua | Commands |
| `/calllua` | Commands that are not supported | Commands |
| `/purgelua` | Commands that are not supported | Commands |
| `lua` | Lua scripting | Lua and JavaScript |
| `python` | Commands that are not supported | Commands |
| `/python` | Commands that are not supported | Commands |
| `/python_call` | Commands that are not supported | Commands |
| `/python_kill` | Commands that are not supported | Commands |
| `/python_load` | Commands that are not supported | Commands |
| `tf.err` | Commands that are not supported | Commands |
| `tf.eval` | Commands that are not supported | Commands |
| `tf.getvar` | Commands that are not supported | Commands |
| `tf.out` | Commands that are not supported | Commands |
| `tf.send` | Commands that are not supported | Commands |
| `tf.tfrc` | Commands that are not supported | Commands |
| `tf.world` | Commands that are not supported | Commands |
| `tf module` | Commands that are not supported | Commands |
| `tf python` | Commands that are not supported | Commands |
| `msdp` | Telnet and game protocols | Scripting language |

Gaps: 0.
