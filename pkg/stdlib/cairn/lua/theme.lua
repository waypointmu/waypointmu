-- SPDX-License-Identifier: GPL-3.0-or-later
-- theme: Themes: role colours, fonts, shapes, sounds and named states.

local core = require("cairn.core")
local abi = require("cairn.host")
local element = require("cairn.element")

local M = {}

--- A theme: role colours, fonts, shapes, sounds and named states (`"normal"`, `"red"`).
--- Field: `name`. Properties: `roles`, `fonts`, `shapes`, `sounds`, `states` (read),
--- `state` (read and write: the world's theme state, which swaps the palette everywhere at once).
local Theme = core.class(nil)
M.Theme = Theme

--- @internal
function Theme:_init(name)
  self.name = name
end

--- @internal
function Theme:_get()
  return abi.wm.theme.get(self.name)
end

--- The theme's colour roles, such as `p` and `bg`.
Theme._getters.roles = function(self) return self:_get().roles end

--- The theme's fonts, by role.
Theme._getters.fonts = function(self) return self:_get().fonts end

--- The theme's named shapes.
Theme._getters.shapes = function(self) return self:_get().shapes end

--- The theme's sound cues, by event.
Theme._getters.sounds = function(self) return self:_get().sounds end

--- The theme's named states, such as `normal` and `red`.
Theme._getters.states = function(self) return self:_get().states end

--- The world's theme state. Setting it swaps the palette everywhere at once (red alert).
Theme._getters.state = function() return abi.wm.theme.get().state end
Theme._setters.state = function(_, s)
  core.flush()
  abi.wm.theme.state(s)
end

--- A new theme with parts of this one replaced.
--- @param over table Parts to replace: `roles`, `fonts`, `shapes`, `sounds`, `states`, `inset`,
--- and an optional `name`.
--- @return Theme The new theme.
function Theme:extend(over)
  over = over or {}
  local name = over.name or (self.name .. "-" .. element.nextSeq())
  return Theme.new(abi.wm.theme.extend(self.name, name, over))
end

--- The built-in themes, and `register` to add one. The namespace `cairn.themes`.
--- @field lcars Theme The LCARS theme.
--- @field plain Theme The plain theme.
M.themes = {
  lcars = Theme.new("lcars"),
  plain = Theme.new("plain"),
}

--- Adds a theme from a spec: `{ name, roles, fonts, shapes, sounds, states, inset }`.
--- @param t table The theme spec.
--- @return Theme The registered theme.
function M.themes.register(t)
  return Theme.new(abi.wm.theme.register(t))
end

return M
