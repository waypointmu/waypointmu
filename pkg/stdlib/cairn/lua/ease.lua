-- SPDX-License-Identifier: GPL-3.0-or-later
-- ease: the easing vocabulary of GMCP+ section 3.2.17. Every cairn port gives these values.

local errors = require("cairn.errors")

local M = {}

local pi = math.pi
local C1 = 1.70158
local C2 = C1 * 1.525
local C3 = C1 + 1
local C4 = (2 * pi) / 3
local C5 = (2 * pi) / 4.5

local function outBounce(t)
  local n = 7.5625
  local d = 2.75
  if t < 1 / d then
    return n * t * t
  end
  if t < 2 / d then
    t = t - 1.5 / d
    return n * t * t + 0.75
  end
  if t < 2.5 / d then
    t = t - 2.25 / d
    return n * t * t + 0.9375
  end
  t = t - 2.625 / d
  return n * t * t + 0.984375
end

-- The "in" form of each family.
local IN = {
  Quad = function(t) return t * t end,
  Cubic = function(t) return t * t * t end,
  Quart = function(t) return t ^ 4 end,
  Quint = function(t) return t ^ 5 end,
  Sine = function(t) return 1 - math.cos((t * pi) / 2) end,
  Expo = function(t)
    if t == 0 then return 0 end
    return 2 ^ (10 * t - 10)
  end,
  Circ = function(t) return 1 - math.sqrt(1 - t * t) end,
  Back = function(t) return C3 * t * t * t - C1 * t * t end,
  Elastic = function(t)
    if t == 0 or t == 1 then return t end
    return -(2 ^ (10 * t - 10)) * math.sin((t * 10 - 10.75) * C4)
  end,
  Bounce = function(t) return 1 - outBounce(1 - t) end,
}

-- The "out" form of each family, the mirror of its "in" curve.
local OUT = {
  Quad = function(t) return 1 - (1 - t) * (1 - t) end,
  Cubic = function(t) return 1 - (1 - t) ^ 3 end,
  Quart = function(t) return 1 - (1 - t) ^ 4 end,
  Quint = function(t) return 1 - (1 - t) ^ 5 end,
  Sine = function(t) return math.sin((t * pi) / 2) end,
  Expo = function(t)
    if t == 1 then return 1 end
    return 1 - 2 ^ (-10 * t)
  end,
  Circ = function(t) return math.sqrt(1 - (t - 1) * (t - 1)) end,
  Back = function(t) return 1 + C3 * (t - 1) ^ 3 + C1 * (t - 1) * (t - 1) end,
  Elastic = function(t)
    if t == 0 or t == 1 then return t end
    return 2 ^ (-10 * t) * math.sin((t * 10 - 0.75) * C4) + 1
  end,
  Bounce = outBounce,
}

-- The "inOut" form of each family.
local INOUT = {
  Quad = function(t)
    if t < 0.5 then return 2 * t * t end
    return 1 - (-2 * t + 2) ^ 2 / 2
  end,
  Cubic = function(t)
    if t < 0.5 then return 4 * t * t * t end
    return 1 - (-2 * t + 2) ^ 3 / 2
  end,
  Quart = function(t)
    if t < 0.5 then return 8 * t ^ 4 end
    return 1 - (-2 * t + 2) ^ 4 / 2
  end,
  Quint = function(t)
    if t < 0.5 then return 16 * t ^ 5 end
    return 1 - (-2 * t + 2) ^ 5 / 2
  end,
  Sine = function(t) return -(math.cos(pi * t) - 1) / 2 end,
  Expo = function(t)
    if t == 0 then return 0 end
    if t == 1 then return 1 end
    if t < 0.5 then return 2 ^ (20 * t - 10) / 2 end
    return (2 - 2 ^ (-20 * t + 10)) / 2
  end,
  Circ = function(t)
    if t < 0.5 then return (1 - math.sqrt(1 - (2 * t) ^ 2)) / 2 end
    return (math.sqrt(1 - (-2 * t + 2) ^ 2) + 1) / 2
  end,
  Back = function(t)
    if t < 0.5 then
      return ((2 * t) ^ 2 * ((C2 + 1) * 2 * t - C2)) / 2
    end
    return ((2 * t - 2) ^ 2 * ((C2 + 1) * (t * 2 - 2) + C2) + 2) / 2
  end,
  Elastic = function(t)
    if t == 0 or t == 1 then return t end
    if t < 0.5 then
      return -(2 ^ (20 * t - 10) * math.sin((20 * t - 11.125) * C5)) / 2
    end
    return (2 ^ (-20 * t + 10) * math.sin((20 * t - 11.125) * C5)) / 2 + 1
  end,
  Bounce = function(t)
    if t < 0.5 then return (1 - outBounce(1 - 2 * t)) / 2 end
    return (1 + outBounce(2 * t - 1)) / 2
  end,
}

local FAMILIES = { "Quad", "Cubic", "Quart", "Quint", "Sine", "Expo", "Circ", "Back", "Elastic", "Bounce" }

--- Every named easing in the version-1 vocabulary, mapped to its curve.
--- Keys are `linear`, `smooth`, and `in`, `out` and `inOut` with each family name.
M.EASINGS = { linear = function(t) return t end, smooth = function(t) return t * t * (3 - 2 * t) end }
for _, family in ipairs(FAMILIES) do
  M.EASINGS["in" .. family] = IN[family]
  M.EASINGS["out" .. family] = OUT[family]
  M.EASINGS["inOut" .. family] = INOUT[family]
end

--- The default easing (section 3.2.17).
M.DEFAULT_EASE = "outCubic"

local function bezier(x1, y1, x2, y2)
  local function bx(s) return 3 * (1 - s) * (1 - s) * s * x1 + 3 * (1 - s) * s * s * x2 + s * s * s end
  local function by(s) return 3 * (1 - s) * (1 - s) * s * y1 + 3 * (1 - s) * s * s * y2 + s * s * s end
  return function(t)
    if t <= 0 then return 0 end
    if t >= 1 then return 1 end
    local lo, hi = 0, 1
    for _ = 1, 40 do
      local mid = (lo + hi) / 2
      if bx(mid) < t then lo = mid else hi = mid end
    end
    return by((lo + hi) / 2)
  end
end

-- The CSS names, which compiled art may use beside the vocabulary (kept out of EASINGS, which is
-- the version-1 vocabulary itself).
local CSS = {
  ease = bezier(0.25, 0.1, 0.25, 1),
  ["ease-in"] = bezier(0.42, 0, 1, 1),
  ["ease-out"] = bezier(0, 0, 0.58, 1),
  ["ease-in-out"] = bezier(0.42, 0, 0.58, 1),
}

--- Returns the curve for a name, or raises. Accepts the names of `EASINGS` plus `steps(n)`
--- (n from 1 to 100), `cubic(x1,y1,x2,y2)` and the CSS names `ease`, `ease-in`, `ease-out`, `ease-in-out`.
--- @param name string|nil An easing name. Nil or "" gives the default.
--- @return function The curve: takes t from 0 to 1, returns the eased value.
--- @raise `UNKNOWN_EASING` for a name outside the vocabulary.
--- @usage
--- local curve = cairn.ease.easeFn("outBack")
--- local v = curve(0.5)
function M.easeFn(name)
  if name == nil or name == "" then return M.EASINGS[M.DEFAULT_EASE] end
  local known = M.EASINGS[name] or CSS[name]
  if known then return known end
  local n = string.match(name, "^steps%((%d+)%)$")
  if n then
    n = tonumber(n)
    if n < 1 or n > 100 then
      error(errors.CairnError("UNKNOWN_EASING", "steps(n) needs n from 1 to 100: " .. name))
    end
    return function(t) return math.min(1, math.floor(t * n) / n) end
  end
  local a, b, c, d = string.match(name, "^cubic%(([%-%d%.]+),([%-%d%.]+),([%-%d%.]+),([%-%d%.]+)%)$")
  if a then
    local x1, y1, x2, y2 = tonumber(a), tonumber(b), tonumber(c), tonumber(d)
    if x1 == nil or y1 == nil or x2 == nil or y2 == nil then
      error(errors.CairnError("UNKNOWN_EASING", "unknown easing: " .. name))
    end
    if x1 < 0 or x1 > 1 or x2 < 0 or x2 > 1 then
      error(errors.CairnError("UNKNOWN_EASING", "cubic() x values must be 0..1: " .. name))
    end
    return bezier(x1, y1, x2, y2)
  end
  error(errors.CairnError("UNKNOWN_EASING", "unknown easing: " .. name))
end

--- Evaluates an easing curve.
--- @param name string An easing name from the vocabulary.
--- @param t number Progress from 0 to 1.
--- @return number The eased value.
--- @raise `UNKNOWN_EASING`.
function M.ease(name, t)
  return M.easeFn(name)(t)
end

return M
