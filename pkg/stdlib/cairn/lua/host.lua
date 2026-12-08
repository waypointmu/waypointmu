-- SPDX-License-Identifier: GPL-3.0-or-later
-- The host seam. Every module reads the host through this file, so a port changes this one line.
-- `require("cairn.host.wpmu")` is resolved by the host's searcher to hosts/cairn.wpmu.lua
-- (docs/porting.md). The ABI object is returned unchanged.
-- Mudlet is detected, so the same library runs there unchanged. WaypointMU's own Mudlet layer also
-- defines getMudletVersion, so a host that has `wpmu` is always WaypointMU.
if rawget(_G, "wpmu") == nil and rawget(_G, "getMudletVersion") ~= nil then
  return require("cairn.host.mudlet")
end
return require("cairn.host.wpmu")
