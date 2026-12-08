-- SPDX-License-Identifier: GPL-3.0-or-later
-- report: what cairn degrades, reported to the client (GMCP+ section 3.3.11). A degraded widget or
-- feature is reported once per library load, so the client's record does not repeat. A host with no
-- `abi.gmcp.supportReport` ignores the report.

local abi = require("cairn.host")

local M = {}
local sent = {}

--- @internal Reports a degraded item to the client as `GNext.Support.Report`, with pkg "" for the client
--- as a whole.
--- @param kind string The item kind: `"widget"` or `"feature"`.
--- @param name string The item's name, such as `"joystick"`.
--- @param reason string The reason name, such as `"unsupported_widget"` or `"not_implemented"`.
function M.reportDegraded(kind, name, reason)
  local key = kind .. " " .. name .. " " .. reason
  if sent[key] then return end
  sent[key] = true
  -- The report is advisory: a client that refuses it (no GMCP, no permission) must not stop a window.
  if abi.gmcp and abi.gmcp.supportReport then pcall(abi.gmcp.supportReport, "", { { kind = kind, name = name, reason = reason } }) end
end

local noted = {}

--- @internal Reports something left out, under a stable code (docs/layout.md): a support report item named
--- `"<CODE> <subject>"` and a line in the log, each once.
--- @param code string The code, such as `"PROP_DROPPED"`.
--- @param subject string What it is about, such as `"label.note"`.
function M.note(code, subject)
  local name = code .. " " .. subject
  if noted[name] then return end
  noted[name] = true
  pcall(abi.log, "warn", "cairn.layout: " .. name)
  M.reportDegraded("feature", name, "not_implemented")
end

return M
