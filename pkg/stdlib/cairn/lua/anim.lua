-- SPDX-License-Identifier: GPL-3.0-or-later
-- anim: animation for cairn (GMCP+ section 3.2.17). Tweens, standard effects, handles, and
-- sequence and parallel. A host that has no animation support degrades: the node shows its end
-- state at once and the handle is already done.
--
-- This module is the namespace `cairn.anim`: its functions are called with a dot, as in
-- `cairn.anim.tween(el, to, opts)`.

local core = require("cairn.core")
local report = require("cairn.report")
local abi = require("cairn.host")
local errors = require("cairn.errors")
local easing = require("cairn.ease")

local M = {}

--- The six standard effects a theme may name (section 3.2.17, theme kinds).
M.EFFECTS = { "sweep", "pulse", "blink", "scan", "shimmer", "flicker" }
local EFFECT_SET = {}
for _, name in ipairs(M.EFFECTS) do EFFECT_SET[name] = true end

-- ---------------------------------------------------------------------------------------------
-- Handles.

--- A running animation. Degraded animations are already done when returned.
--- Fields: `done` (true once it has finished or been stopped) and `kind` (`"tween"`, `"effect"`,
--- `"sequence"` or `"parallel"`).
--- @usage
--- local h = el:animate({ opacity = 0 }, { ms = 300 })
--- h:onDone(function() el:dispose() end)
local AnimHandle = core.class(nil)
M.AnimHandle = AnimHandle

function AnimHandle:_init(kind)
  self.done = false
  self.kind = kind
  self._hostId = nil
  self._listeners = {}
end

--- Calls `fn` once the animation finishes or stops. If it already has, `fn` is called now.
--- @param fn function The listener, called with the handle.
--- @return AnimHandle This handle, for chaining.
function AnimHandle:onDone(fn)
  if self.done then
    fn(self)
  else
    table.insert(self._listeners, fn)
  end
  return self
end

--- Stops the animation. The options are passed to the host, which jumps to the end state when
--- `finish = true`; this library does not jump by itself.
--- @param opts table|nil `{ finish = true }`, passed to the host.
function AnimHandle:stop(opts)
  if self.done then return end
  if self._stopper then self._stopper(opts or {}) end
  if self._hostId ~= nil and abi.anim.available then abi.anim.stop(self._hostId, opts or {}) end
  self:_finish()
end

--- Pauses a running animation. A host that cannot pause degrades to a no-op.
function AnimHandle:pause()
  if not self.done and self._hostId ~= nil and abi.anim.available then abi.anim.pause(self._hostId) end
end

--- Resumes a paused animation.
function AnimHandle:resume()
  if not self.done and self._hostId ~= nil and abi.anim.available then abi.anim.resume(self._hostId) end
end

--- @internal
function AnimHandle:_finish()
  if self.done then return end
  self.done = true
  local ls = self._listeners
  self._listeners = {}
  for _, fn in ipairs(ls) do fn(self) end
end

--- Whether the player asks for less motion. The host reports it in its window-manager info
--- (`reducedMotion`); a host that does not report it gives false.
--- @return boolean True when transitions and effects should not animate.
--- @usage if cairn.reducedMotion() then ... end
function M.reducedMotion()
  local info = abi.wm.info()
  return type(info) == "table" and info.reducedMotion == true
end

-- A handle that is done at once: a degraded animation.
local function doneNow(kind)
  local h = AnimHandle.new(kind)
  h:_finish()
  return h
end

-- Records the id the host returned for a started animation and registers the done callback. A
-- host that returns no id (nil) cannot report the animation, so the handle finishes at once, as a
-- degraded animation does, and abi.anim.done is not called with it.
local function hostId(id, h)
  if id == nil then
    h:_finish()
    return nil
  end
  abi.anim.done(id, function() h:_finish() end)
  return id
end

-- A host may have animation and still refuse a node (WaypointMU animates only its own named elements).
local function refused(target, what)
  report.note("EFFECT_DROPPED", tostring(target._as or target.widget or "node") .. "." .. what)
end

-- Validates an options table's duration and easing.
local function checkTween(opts)
  local ms = core.nullish(opts.ms, 200)
  if ms < 0 or ms > 5000 then
    error(errors.CairnError("LIMIT_EXCEEDED", "tween ms must be 0 to 5000: " .. core.numstr(ms)))
  end
  local ease = core.nullish(opts.ease, easing.DEFAULT_EASE)
  easing.easeFn(ease) -- raises UNKNOWN_EASING
  return ms, ease
end

-- ---------------------------------------------------------------------------------------------
-- Tweens, effects and combinators.

--- Animates the properties of a node from their current values to `to`. The renderer steps the
--- animation; no script runs per frame.
--- @param target table The node to animate (anything with an `id` and `_tweenFallback`).
--- @param to table The property values to reach, by name.
--- @param opts table|nil Timing and easing: `ms` (0 to 5000, default 200), `ease` (default
--- `"outCubic"`), `delay`, `loop`, `yoyo`, and `onDone`.
--- @return AnimHandle The handle.
--- @raise `UNKNOWN_EASING` or `LIMIT_EXCEEDED`.
--- @degrades On a host without animation: the end state is set at once and the handle is done.
--- @usage cairn.anim.tween(el, { y = 410 }, { ms = 350, ease = "outBack" })
function M.tween(target, to, opts)
  opts = opts or {}
  local ms, ease = checkTween(opts)
  -- A part of a compiled drawing (`art:target(ref)`) is moved by the drawing itself.
  if target._artTween then
    if M.reducedMotion() then
      target:_tweenFallback(to)
      return doneNow("tween")
    end
    local h = AnimHandle.new("tween")
    if opts.onDone then h:onDone(opts.onDone) end
    target:_artTween(to, { ms = ms, ease = ease, delay = opts.delay, loop = opts.loop, yoyo = opts.yoyo }, h)
    return h
  end
  if not abi.anim.available then
    report.reportDegraded("feature", "animation", "not_implemented")
    target:_tweenFallback(to)
    return doneNow("tween")
  end
  -- Reduced motion completes the transition at once, on the same path as a host without animation.
  if M.reducedMotion() then
    target:_tweenFallback(to)
    return doneNow("tween")
  end
  local h = AnimHandle.new("tween")
  if opts.onDone then h:onDone(opts.onDone) end
  local ran, id = pcall(abi.anim.tween, target.id, to, {
    ms = ms,
    ease = ease,
    delay = core.nullish(opts.delay, 0),
    loop = core.nullish(opts.loop, 0),
    yoyo = opts.yoyo and true or false,
  })
  if not ran then
    refused(target, "tween")
    target:_tweenFallback(to)
    h:_finish()
    return h
  end
  h._hostId = hostId(id, h)
  return h
end

--- Plays one of the six standard effects on a node until it is stopped, or for `ms`.
--- @param target table The node.
--- @param name string One of `EFFECTS`.
--- @param opts table|nil `period` (one cycle, ms), `ms` (total time, optional), and `onDone`.
--- @return AnimHandle The handle.
--- @raise `UNKNOWN_EFFECT` for a name outside the standard six.
--- @degrades On a host without animation: no effect is drawn and the handle is done.
function M.effect(target, name, opts)
  opts = opts or {}
  if not EFFECT_SET[name] then
    error(errors.CairnError("UNKNOWN_EFFECT", "unknown effect: " .. tostring(name)))
  end
  if target._artEffect then
    if M.reducedMotion() then return doneNow("effect") end
    local h = AnimHandle.new("effect")
    if opts.onDone then h:onDone(opts.onDone) end
    target:_artEffect(name, opts, h)
    return h
  end
  if not abi.anim.available then
    report.reportDegraded("feature", "animation", "not_implemented")
    return doneNow("effect")
  end
  if M.reducedMotion() then return doneNow("effect") end
  local h = AnimHandle.new("effect")
  if opts.onDone then h:onDone(opts.onDone) end
  local ran, id = pcall(abi.anim.effect, target.id, name, {
    period = core.nullish(opts.period, 1000),
    ms = core.nullish(opts.ms, 0),
  })
  if not ran then
    refused(target, name)
    h:_finish()
    return h
  end
  h._hostId = hostId(id, h)
  return h
end

--- Stops an animation: the namespace form of `handle:stop(opts)` (GMCP+ section 3.2.17).
--- @param handle AnimHandle The handle.
--- @param opts table|nil `{ finish = true }` to jump to the end state first.
function M.stop(handle, opts)
  handle:stop(opts)
end

--- Pauses an animation: the namespace form of `handle:pause()`.
--- @param handle AnimHandle The handle.
function M.pause(handle)
  handle:pause()
end

--- Resumes a paused animation: the namespace form of `handle:resume()`.
--- @param handle AnimHandle The handle.
function M.resume(handle)
  handle:resume()
end

--- Runs one of a compiled drawing's animations, declared or made with `art:define`, as a handle: the same
--- as `art:run(id, opts)`.
--- @param art ArtElement The drawing.
--- @param id string The animation.
--- @param opts table|nil `onDone`.
--- @return AnimHandle Done when it has played through; one that repeats is done when stopped.
function M.play(art, id, opts)
  local h = AnimHandle.new("animation")
  if opts and opts.onDone then h:onDone(opts.onDone) end
  art:_run(id, h)
  return h
end

--- Returns a handle that finishes when every given step has finished, one after another in the order given.
--- A step is a handle, or a function that starts something and returns its handle: a function is called
--- only when its turn comes, which is how animations are chained. Stopping the sequence stops the step
--- that runs and starts no more.
--- @param ... AnimHandle|function The steps, in order.
--- @return AnimHandle The combined handle.
--- @usage cairn.anim.sequence(function() return a:target("lid"):animate({ y = -20 }) end,
---   function() return a:run("glow") end)
function M.sequence(...)
  local steps = { ... }
  local out = AnimHandle.new("sequence")
  local current = nil
  out._stopper = function(opts)
    out._halted = true
    if current then current:stop(opts) end
  end
  local function step(i)
    if out._halted then return end
    if i > #steps then
      out:_finish()
      return
    end
    local h = steps[i]
    if type(h) == "function" then h = h() end
    if not h then return step(i + 1) end
    current = h
    h:onDone(function() step(i + 1) end)
  end
  step(1)
  return out
end

--- Returns a handle that finishes when every given handle has finished. A step may also be a function that
--- starts something and returns its handle, as for `sequence`. Stopping it stops them all.
--- @param ... AnimHandle|function The handles.
--- @return AnimHandle The combined handle.
function M.parallel(...)
  local handles = {}
  for i = 1, select("#", ...) do
    local h = select(i, ...)
    if type(h) == "function" then h = h() end
    handles[#handles + 1] = h
  end
  local out = AnimHandle.new("parallel")
  out._stopper = function(opts)
    for _, h in ipairs(handles) do h:stop(opts) end
  end
  local left = #handles
  if left == 0 then out:_finish() end
  for _, h in ipairs(handles) do
    h:onDone(function()
      left = left - 1
      if left == 0 then out:_finish() end
    end)
  end
  return out
end

--- Evaluates an easing curve.
--- @param name string An easing name from the vocabulary.
--- @param t number Progress from 0 to 1.
--- @return number The eased value.
--- @raise `UNKNOWN_EASING`.
function M.ease(name, t)
  return easing.easeFn(name)(t)
end

return M
