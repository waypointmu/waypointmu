-- SPDX-License-Identifier: GPL-3.0-or-later
-- mud3dcamera: the viewscreen's camera and magnification maths for cairn.mud3d (SPEC section 10).
--
-- One switch. On the WaypointMU host the engine's Go functions answer (wpmu.ui._raw.mud3d.camera_for and friends,
-- bound with `bind`); with no host the functions below answer, from the same formulas as ui/mud3d (camera.go,
-- magnify.go). The vectors in tests/vectors/camera are the check that the two agree.
--
-- Angles are degrees, distances metres, as the engine's. A view is { bearing, mark, roll, frame_m, fov_h }.
-- Pure Lua 5.1, double precision, no other part of cairn.

local M = {}

-- The engine's primitives: a table { camera_for, camera_from_feed, mag_fov, auto_mag, apparent_px, vertical_fov }, or a
-- function that returns it (read at each call, so a host can set it after cairn loads).
local source = nil

--- Binds the engine's primitives (wpmu.ui._raw.mud3d). A function is asked at each call. nil unbinds.
function M.bind(prims)
  source = prims
end

local function host()
  local h = source
  if type(h) == "function" then h = h() end
  return type(h) == "table" and h or nil
end

--- True when the engine answers the calls.
function M.bound() return host() ~= nil end

-- The engine's rule: positive roll is the starboard wing down.
local ROLL_RIGHT = -1.0
-- The engine's magnification steps (1 to 1e8), used when no steps are given.
local MAG_STEPS = { 1, 3, 10, 30, 100, 300, 1e3, 3e3, 1e4, 3e4, 1e5, 3e5, 1e6, 3e6, 1e7, 3e7, 1e8 }
local DEFAULT_FOV = 90
local MARKER_PX = 4

local function rad(d) return d * math.pi / 180 end
local function deg(r) return r * 180 / math.pi end

local function wrap360(d)
  d = math.fmod(d, 360)
  if d < 0 then d = d + 360 end
  return d
end

--- The own ship's nose, starboard and up vectors in the stage frame (bearing 0 is +X, counter-clockwise; mark up).
local function basis(bearing, mark, roll)
  local b, m, r = rad(bearing), rad(mark), rad(roll) * ROLL_RIGHT
  local sb, cb, sm, cm = math.sin(b), math.cos(b), math.sin(m), math.cos(m)
  local nose = { cm * cb, cm * sb, sm }
  local s0 = { sb, -cb, 0 }
  local u0 = { -sm * cb, -sm * sb, cm }
  local sr, cr = math.sin(r), math.cos(r)
  local star, up = {}, {}
  for i = 1, 3 do
    star[i] = s0[i] * cr + u0[i] * sr
    up[i] = u0[i] * cr - s0[i] * sr
  end
  return nose, star, up
end

-- A direction back as an absolute bearing and mark.
local function angles(d)
  local bearing = wrap360(deg(math.atan2(d[2], d[1])))
  local s = math.max(-1, math.min(1, d[3]))
  return bearing, deg(math.asin(s))
end

local function frameFor(sizeM, follow)
  if not sizeM or sizeM <= 0 then return 0 end
  if follow then return 0.75 * sizeM end
  return 0.6 * sizeM
end

local function local_camera_for(mode, own, target)
  local bearing, mark, roll = own.bearing or 0, own.mark or 0, own.roll or 0
  local nose, star = basis(bearing, mark, roll)
  local function neg(d) return { -d[1], -d[2], -d[3] } end
  local dir
  if mode == "forward" then
    dir = nose
  elseif mode == "aft" then
    dir = neg(nose)
  elseif mode == "starboard" then
    dir = star
  elseif mode == "port" then
    dir = neg(star)
  elseif mode == "track" or mode == "follow" then
    return { bearing = wrap360(target.bearing or 0), mark = target.mark or 0, roll = roll,
      frame_m = frameFor(target.size_m, mode == "follow"), fov_h = DEFAULT_FOV }
  else
    return nil -- "free", or an unknown mode: the user keeps their own orbit
  end
  local b, m = angles(dir)
  return { bearing = b, mark = m, roll = roll, frame_m = 0, fov_h = DEFAULT_FOV }
end

local function local_mag_fov(base, mag)
  if not base or base <= 0 then base = DEFAULT_FOV end
  if not mag or mag < 1 then mag = 1 end
  return deg(2 * math.atan(math.tan(rad(base) / 2) / mag))
end

local function local_auto_mag(size, dist, frac, steps, current)
  steps = steps or MAG_STEPS
  if #steps == 0 then return 1 end
  if not frac or frac <= 0 then frac = 0.25 end
  if not dist or dist <= 0 or not size or size <= 0 then return steps[1] end
  local want = math.max(steps[1], 2 * dist * frac / size)
  if current and current >= steps[1] and math.abs(math.log(current / want)) < math.log(1.25) then
    return current
  end
  local best = steps[1]
  for _, s in ipairs(steps) do
    if math.abs(math.log(s / want)) < math.abs(math.log(best / want)) then best = s end
  end
  return best
end

local function local_apparent_px(w, size, dist, fov)
  if not dist or dist <= 0 then return math.huge end
  if not fov or fov <= 0 then fov = DEFAULT_FOV end
  return w * (size / dist) / (2 * math.tan(rad(fov) / 2))
end

local function local_vertical_fov(fov, w, h)
  if not w or not h or w <= 0 or h <= 0 or not fov or fov <= 0 then return 0 end
  return deg(2 * math.atan(math.tan(rad(fov) / 2) * h / w))
end

-- The one switch: each call goes to the engine when bound, else to the local formula.
local function pick(name, fallback)
  return function(...)
    local h = host()
    if h and type(h[name]) == "function" then
      return h[name](...)
    end
    return fallback(...)
  end
end

--- The view of a mode for an own ship and a target (absolute bearing and mark, size in metres). nil for "free".
M.camera_for = pick("camera_for", function(mode, own, target)
  return local_camera_for(mode, own or {}, target or {})
end)

--- The view the viewscreen feed gives (view_bearing, view_mark and fov, the horizontal field).
M.camera_from_feed = pick("camera_from_feed", function(bearing, mark, fov)
  return { bearing = wrap360(bearing or 0), mark = mark or 0, roll = 0, frame_m = 0, fov_h = fov or 0 }
end)

--- The horizontal field at a magnification: 2*atan(tan(base/2)/mag).
M.mag_fov = pick("mag_fov", local_mag_fov)

--- The magnification for a target that fills frac of the width (steps nil is the engine's 17).
M.auto_mag = pick("auto_mag", local_auto_mag)

--- Width in pixels of an object (diameter, metres) at a distance; math.huge at a distance of 0 or less.
--- The engine returns null there; this maps it to math.huge.
M.apparent_px = function(w, size, dist, fov)
  local h = host()
  if h and type(h.apparent_px) == "function" then
    local px = h.apparent_px(w, size, dist, fov)
    if px == nil then return math.huge end
    return px
  end
  return local_apparent_px(w, size, dist, fov)
end

--- The vertical field for a horizontal one on a w by h picture (the renderer takes the vertical).
M.vertical_fov = pick("vertical_fov", local_vertical_fov)

--- A marker is drawn instead of a model under this many pixels.
M.MARKER_PX = MARKER_PX

M.MAG_STEPS = MAG_STEPS

return M
