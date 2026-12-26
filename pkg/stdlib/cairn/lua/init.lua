-- SPDX-License-Identifier: GPL-3.0-or-later
-- cairn: the UI library for Lua, the twin of cairn-js. `require("cairn")` returns this table.
--
-- Windows, screens, themes, widgets, containers and workspaces are built on the host ABI
-- (src/host.lua). Every name is the same as in cairn-js; method calls take a colon.
--
-- This file is the entry, the equivalent of cairn-js's src/index.ts. It collects the public names
-- from the modules and publishes them with the host's install.

local core = require("cairn.core")
local host = require("cairn.host")
local errors = require("cairn.errors")
local ease = require("cairn.ease")
local anim = require("cairn.anim")
local data = require("cairn.data")
local element = require("cairn.element")
local containers = require("cairn.containers")
local widgets = require("cairn.widgets")
local windowmod = require("cairn.window")
local screen = require("cairn.screen")
local thememod = require("cairn.theme")
local wmmod = require("cairn.wm")
local workspace = require("cairn.workspace")
local from = require("cairn.from")
local xmlmod = require("cairn.xml")
local layoutmod = require("cairn.layout")
local client = require("cairn.client")
local scopemod = require("cairn.scope")
local services = require("cairn.services")
local mud3d = require("cairn.mud3d")
local widgetmod = require("cairn.widget")

local cairn = {}

--- The version of this library.
cairn.version = scopemod.VERSION

--- The engine a host must be at least, as the library record states it (the same string as cairn-js's `requiresEngine`).
cairn.requiresEngine = ">=0.1.0-beta9"

--- The feature sets this build claims (GMCP+ section 3.2.11). A set is claimed only when every part
--- of it is implemented and checked. None is claimed yet, so the table is empty.
cairn.features = {}

-- Widgets, the spec's core and optional ones.
cairn.Bar = widgets.Bar
cairn.Toggle = widgets.Toggle
cairn.Log = widgets.Log
cairn.Textport = widgets.Textport
cairn.Graph = widgets.Graph
cairn.Slider = widgets.Slider
cairn.Joystick = widgets.Joystick
cairn.Lights = widgets.Lights
cairn.Viewscreen = widgets.Viewscreen

-- Widgets.
cairn.Console = widgets.Console
cairn.ConsoleElement = widgets.ConsoleElement
cairn.Label = widgets.Label
cairn.Gauge = widgets.Gauge
cairn.Button = widgets.Button
cairn.Input = widgets.Input
cairn.Select = widgets.Select
cairn.Checkbox = widgets.Checkbox
cairn.List = widgets.List
cairn.Tree = widgets.Tree
cairn.Table = widgets.Table
cairn.Map = widgets.Map
cairn.Radar = widgets.Radar
cairn.Image = widgets.Image
cairn.Scene = widgets.Scene
cairn.Editor = widgets.Editor
cairn.Menubar = widgets.Menubar
cairn.Statusbar = widgets.Statusbar
cairn.Elbow = widgets.Elbow
cairn.Band = widgets.Band

-- Containers.
cairn.Stack = containers.Stack
cairn.Grid = containers.Grid
cairn.Split = containers.Split
cairn.Tabs = containers.Tabs
cairn.Frame = containers.Frame
cairn.Canvas = containers.Canvas

-- Animation: the namespace, and its handle and vocabulary.
cairn.anim = anim
cairn.reducedMotion = anim.reducedMotion
cairn.tween = anim.tween
cairn.effect = anim.effect
cairn.sequence = anim.sequence
cairn.parallel = anim.parallel
cairn.ease = anim.ease
cairn.EFFECTS = anim.EFFECTS
cairn.EASINGS = ease.EASINGS
cairn.AnimHandle = anim.AnimHandle

-- Errors.
cairn.CairnError = errors.CairnError
cairn.CairnUnsupported = errors.CairnUnsupported

-- Data, computed values and verbs.
cairn.data = data.data
cairn.computed = data.computed
cairn.verb = data.verb
cairn.Computed = data.Computed
cairn.Verb = data.Verb

-- Elements.
cairn.flush = core.flush
cairn.batch = core.batch
cairn.Element = element.Element
cairn.Container = element.Container

-- Windows, screens, themes and the window manager.
cairn.Window = windowmod.Window
cairn.Screen = screen.Screen
cairn.Theme = thememod.Theme
cairn.themes = thememod.themes
cairn.WindowManager = wmmod.WindowManager
cairn.wm = wmmod.wm

-- Real widgets in a few lines (docs/widget.md).
cairn.widget = widgetmod

-- The XML reader (layer 1 of the layout loader).
cairn.xml = xmlmod
cairn.layout = layoutmod
-- Compiled art, and a picture from a script's own SVG text.
cairn.mudart = layoutmod.mudart
cairn.svg = layoutmod.svg

-- 3D models (experimental, docs/mud3d.md).
cairn.mud3d = mud3d

-- Workspaces and plain table trees.
cairn.Workspace = workspace.Workspace
cairn.workspace = workspace.workspace
cairn.from = from.from

-- Host services (docs/services.md).
cairn.client = client.client
cairn.log = client.log
cairn.fs = client.fs
cairn.timer = client.timer
cairn.game = client.game
cairn.command = client.command
cairn.native = client.native
cairn.overlay = client.overlay
cairn.scope = scopemod.scope
cairn.Scope = scopemod.Scope
cairn.store = services.store
cairn.triggers = services.triggers
cairn.line = services.line
cairn.session = services.session
cairn.sessions = services.sessions
cairn.gmcp = services.gmcp
cairn.msdp = services.msdp
cairn.pkg = services.pkg
cairn.events = services.events
cairn.perm = services.perm
cairn.worlds = services.worlds
cairn.screens = services.screens
cairn.bar = services.bar
cairn.menu = services.menu
cairn.chrome = services.chrome
cairn.arrangement = services.arrangement
cairn.exec = services.exec
cairn.dialog = services.dialog
cairn.target = services.target
cairn.raw = services.raw

-- Publishes the public API on the host (wpmu.ui).
host.install(cairn)

return cairn
