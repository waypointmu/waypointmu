-- SPDX-License-Identifier: GPL-3.0-or-later
-- errors: the errors cairn raises. Every error is a table with a `code` field and a `message`,
-- raised with error() and caught with pcall (GMCP+ section 3.2.10).

local M = {}

local ErrorMT = {
  __tostring = function(e)
    return e.name .. " [" .. e.code .. "]: " .. e.message
  end,
}

--- An error raised by cairn, with a stable `code` a package can test for.
--- Build one with `CairnError(code, message)` and raise it with `error(e)`.
--- @param code string A stable code, such as "UNKNOWN_EASING" or "UNSUPPORTED".
--- @param message string A message for people.
--- @return table The error object, with fields `name`, `code` and `message`.
--- @usage
--- local ok, e = pcall(cairn.ease, "nope", 0.5)
--- if not ok and e.code == "UNKNOWN_EASING" then ... end
function M.CairnError(code, message)
  return setmetatable({ name = "CairnError", code = code, message = message }, ErrorMT)
end

--- Raised by a raising stub: a call that returns a value or changes state a package reads back,
--- on a host that does not implement it. The package may catch it (GMCP+ section 3.2.10).
--- @param cairnName string The cairn name, such as "anim.progress".
--- @param feature string The feature set, such as "animation" (section 3.2.11).
--- @return table The error object, with `code` "UNSUPPORTED", `cairnName` and `feature`.
--- @usage
--- local ok, e = pcall(host_thing)
--- if not ok and e.code == "UNSUPPORTED" then value = nil end
function M.CairnUnsupported(cairnName, feature)
  return setmetatable({
    name = "CairnUnsupported",
    code = "UNSUPPORTED",
    message = cairnName .. " is not supported on this host (feature " .. feature .. ")",
    cairnName = cairnName,
    feature = feature,
  }, ErrorMT)
end

return M
