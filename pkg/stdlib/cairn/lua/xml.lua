-- SPDX-License-Identifier: GPL-3.0-or-later
-- xml: A small XML reader that produces a neutral DOM. Layer 1 of the layout loader: a host may supply its
-- own parser (`abi.xml.parse`, or `cairn.xml.useNative`); otherwise the portable scanner below reads the
-- text. The scanner is pure Lua 5.1: one pass over the string with plain `string.find` searches and Lua
-- patterns, no library. It is the twin of cairn-js's src/xml.ts and reads the same text to the same DOM.
--
-- Differences from cairn-js, all because Lua strings are bytes: positions and columns are byte offsets
-- (cairn-js converts its UTF-16 positions to UTF-8 bytes, so the numbers agree), and the size cap counts bytes.

local abi = require("cairn.host")
local errors = require("cairn.errors")

local M = {}

local find, sub, byte = string.find, string.sub, string.byte

-- table.concat that survives gopher-lua's register limit: long lists are joined in slices of 200.
local function concatAll(t)
  while #t > 200 do
    local nxt = {}
    for i = 1, #t, 200 do nxt[#nxt + 1] = table.concat(t, "", i, math.min(i + 199, #t)) end
    t = nxt
  end
  return table.concat(t)
end

--- The longest XML text read, in bytes. The spec sets no layout limit; this reuses 3.3.2's 2 MiB module limit.
M.MAX_XML_CHARS = 2 * 1024 * 1024
--- The deepest element nesting read.
M.MAX_XML_DEPTH = 64

-- ---------------------------------------------------------------------------------------------
-- Errors.

--- An XML error: code `BAD_XML`, with the position of the first problem.
--- @param msg string What is wrong.
--- @param line number The line, from 1.
--- @param col number The column in UTF-8 bytes, from 1.
--- @return table The error, a CairnError with `line` and `col`.
--- @usage
--- local ok, e = pcall(cairn.xml.parse, "<a>")
--- if not ok then print(e.code, e.line, e.col) end
function M.XmlError(msg, line, col)
  local e = errors.CairnError("BAD_XML", "xml: line " .. line .. ", column " .. col .. ": " .. msg)
  e.line = line
  e.col = col
  return e
end

-- Raises BAD_XML at byte position `pos` (1-based) of `text`.
local function fail(text, pos, msg)
  local stop = math.min(pos, #text + 1)
  local line = 1
  local ls = 1
  if sub(text, 1, 3) == "\239\187\191" then ls = 4 end -- a byte-order mark is not counted
  local nl = find(text, "\n", 1, true)
  while nl and nl < stop do
    line = line + 1
    ls = nl + 1
    nl = find(text, "\n", nl + 1, true)
  end
  error(M.XmlError(msg, line, stop - ls + 1), 0)
end

-- ---------------------------------------------------------------------------------------------
-- Characters.

local function utf8char(cp)
  if cp < 0x80 then return string.char(cp) end
  if cp < 0x800 then return string.char(0xC0 + math.floor(cp / 64), 0x80 + cp % 64) end
  if cp < 0x10000 then
    return string.char(0xE0 + math.floor(cp / 4096), 0x80 + math.floor(cp / 64) % 64, 0x80 + cp % 64)
  end
  return string.char(0xF0 + math.floor(cp / 262144), 0x80 + math.floor(cp / 4096) % 64, 0x80 + math.floor(cp / 64) % 64, 0x80 + cp % 64)
end

-- Line ends: CRLF and CR read as LF.
local function norm(s)
  if not find(s, "\r", 1, true) then return s end
  s = string.gsub(s, "\r\n", "\n")
  return (string.gsub(s, "\r", "\n"))
end

-- Decodes the five predefined entities and numeric references, and normalises line ends. `start` is the
-- 1-based position of `raw` in `text`, for error positions.
local function decode(text, raw, start)
  local out = {}
  local from = 1
  local amp = find(raw, "&", 1, true)
  while amp do
    out[#out + 1] = sub(raw, from, amp - 1)
    local semi = find(raw, ";", amp + 1, true)
    if not semi then fail(text, start + amp - 1, "an entity has no ';'") end
    local name = sub(raw, amp + 1, semi - 1)
    if name == "lt" then out[#out + 1] = "<"
    elseif name == "gt" then out[#out + 1] = ">"
    elseif name == "amp" then out[#out + 1] = "&"
    elseif name == "quot" then out[#out + 1] = '"'
    elseif name == "apos" then out[#out + 1] = "'"
    elseif byte(name, 1) == 35 then
      local hex = byte(name, 2) == 120
      local digits = hex and sub(name, 3) or sub(name, 2)
      local code = 0
      local ok = #digits > 0 and #digits <= 8
      local k = 1
      while ok and k <= #digits do
        local d = byte(digits, k)
        local v = -1
        if d >= 48 and d <= 57 then v = d - 48
        elseif hex and d >= 97 and d <= 102 then v = d - 87
        elseif hex and d >= 65 and d <= 70 then v = d - 55 end
        if v < 0 then ok = false else code = code * (hex and 16 or 10) + v end
        k = k + 1
      end
      if not ok or code == 0 or code > 0x10FFFF or (code >= 0xD800 and code <= 0xDFFF) then
        fail(text, start + amp - 1, "a character reference is not valid")
      end
      out[#out + 1] = utf8char(code)
    else
      fail(text, start + amp - 1, "unknown entity &" .. name .. ";")
    end
    from = semi + 1
    amp = find(raw, "&", from, true)
  end
  out[#out + 1] = sub(raw, from)
  return norm(concatAll(out))
end

-- ---------------------------------------------------------------------------------------------
-- The scanner.

local NAME = "^[A-Za-z_:\128-\255][A-Za-z0-9_:%.%-\128-\255]*"

--- The scanner's state, so a read can pause and resume (see `layout.parseXMLChunked`). Fields are private.
--- Make one with `cairn.xml.Scanner(text)`.
local Scanner = {}
Scanner.__index = Scanner

--- Makes a scanner for a text. Call `run` to read, and `result` once `done`.
--- @param text string The XML text.
--- @return table The scanner, with `run(budgetMs)`, `done()` and `result()`.
--- @raise `BAD_XML` when the text is longer than `MAX_XML_CHARS`.
function M.Scanner(text)
  if #text > M.MAX_XML_CHARS then fail(text, 1, "the XML is longer than " .. M.MAX_XML_CHARS .. " bytes") end
  local s = setmetatable({ text = text, i = 1, stack = {}, root = nil, count = 0, tp = 1, tline = 1, tls = 1, nl = false }, Scanner)
  if sub(text, 1, 3) == "\239\187\191" then
    s.i = 4
    s.tp = 4
    s.tls = 4
  end
  return s
end

--- True when the whole text has been read.
--- @return boolean Whether the read is finished.
function Scanner:done()
  return self.root ~= nil and #self.stack == 0 and self.i > #self.text
end

--- The root element, once `done`.
--- @return table The DOM root.
--- @raise `BAD_XML` when the text has not been read to its end.
function Scanner:result()
  if not self:done() then fail(self.text, self.i, "the XML has not been read to its end") end
  return self.root
end

-- Moves the line tracker to byte p (never backwards); returns the 1-based column in bytes. `tline` is the line.
function Scanner:_track(p)
  local t = self.text
  if self.nl == false then self.nl = find(t, "\n", 1, true) end
  while self.nl and self.nl < p do
    self.tline = self.tline + 1
    self.tls = self.nl + 1
    self.nl = find(t, "\n", self.nl + 1, true)
  end
  return p - self.tls + 1
end

function Scanner:_name()
  local s, e = find(self.text, NAME, self.i)
  if not s then fail(self.text, self.i, "a name was expected") end
  self.i = e + 1
  return sub(self.text, s, e)
end

function Scanner:_skipSpace()
  local _, e = find(self.text, "^[ \t\r\n]*", self.i)
  self.i = e + 1
end

function Scanner:_addText(s)
  local el = self.stack[#self.stack]
  local kids = el.children
  local last = kids[#kids]
  if last and last.name == nil then last.text = last.text .. s else kids[#kids + 1] = { text = s } end
  el.text = el.text .. s
end

--- Reads until `budgetMs` has passed (0 or nil: no limit) or the text ends.
--- @param budgetMs number|nil The time to read for, in milliseconds (CPU time, `os.clock`).
--- @return boolean True when finished.
--- @raise `BAD_XML` with `line` and `col`.
function Scanner:run(budgetMs)
  local t = self.text
  local n = #t
  local deadline = nil
  if budgetMs and budgetMs > 0 then deadline = os.clock() + budgetMs / 1000 end
  local stack = self.stack
  while self.i <= n do
    if deadline then
      self.count = self.count + 1
      if self.count % 128 == 0 and os.clock() > deadline then return false end
    end
    local lt = find(t, "<", self.i, true)
    if not lt then
      if #stack > 0 then fail(t, n + 1, "the element <" .. stack[#stack].name .. "> is not closed") end
      if self.root == nil then fail(t, n + 1, "there is no root element") end
      local bad = find(t, "[^ \t\r\n]", self.i)
      if bad then fail(t, bad, "text after the root element") end
      self.i = n + 1
      break
    end
    if lt > self.i then
      local seg = sub(t, self.i, lt - 1)
      if #stack == 0 then
        local bad = find(seg, "[^ \t\r\n]")
        if bad then fail(t, self.i + bad - 1, self.root and "text after the root element" or "text before the root element") end
      else
        if find(seg, "&", 1, true) then self:_addText(decode(t, seg, self.i)) else self:_addText(norm(seg)) end
      end
      self.i = lt
    end
    local c1 = byte(t, lt + 1)
    if c1 == 33 then -- <!
      if sub(t, lt, lt + 3) == "<!--" then
        local e = find(t, "-->", lt + 4, true)
        if not e then fail(t, lt, "a comment is not closed") end
        self.i = e + 3
      elseif sub(t, lt, lt + 8) == "<![CDATA[" then
        if #stack == 0 then fail(t, lt, "CDATA outside the root element") end
        local e = find(t, "]]>", lt + 9, true)
        if not e then fail(t, lt, "a CDATA section is not closed") end
        self:_addText(norm(sub(t, lt + 9, e - 1)))
        self.i = e + 3
      else
        fail(t, lt, "a DTD or other <! declaration is not allowed")
      end
    elseif c1 == 63 then -- <?
      local e = find(t, "?>", lt + 2, true)
      if not e then fail(t, lt, "a processing instruction is not closed") end
      self.i = e + 2
    elseif c1 == 47 then -- </
      self.i = lt + 2
      local nm = self:_name()
      self:_skipSpace()
      if byte(t, self.i) ~= 62 then fail(t, self.i, "'>' was expected") end
      self.i = self.i + 1
      local open = stack[#stack]
      if not open then fail(t, lt, "an end tag has no start tag") end
      stack[#stack] = nil
      if open.name ~= nm then fail(t, lt, "the end tag </" .. nm .. "> does not match <" .. open.name .. ">") end
    else
      if #stack == 0 and self.root ~= nil then fail(t, lt, "more than one root element") end
      if #stack >= M.MAX_XML_DEPTH then fail(t, lt, "elements are nested deeper than " .. M.MAX_XML_DEPTH) end
      local col = self:_track(lt)
      local line = self.tline
      self.i = lt + 1
      local el = { name = self:_name(), attrs = {}, attrOrder = {}, children = {}, text = "", line = line, col = col }
      local selfClosed = false
      while true do
        local before = self.i
        self:_skipSpace()
        local c = byte(t, self.i)
        if c == 62 then
          self.i = self.i + 1
          break
        end
        if c == 47 then
          if byte(t, self.i + 1) ~= 62 then fail(t, self.i, "'>' was expected after '/'") end
          self.i = self.i + 2
          selfClosed = true
          break
        end
        if self.i == before then fail(t, self.i, "a space was expected between attributes") end
        if self.i > n then fail(t, n + 1, "a start tag is not closed") end
        local apos = self.i
        local aname = self:_name()
        if aname == "__proto__" then fail(t, apos, "the attribute name __proto__ is reserved") end
        if el.attrs[aname] ~= nil then fail(t, apos, "the attribute " .. aname .. " is repeated") end
        self:_skipSpace()
        if byte(t, self.i) ~= 61 then fail(t, self.i, "'=' was expected after the attribute " .. aname) end
        self.i = self.i + 1
        self:_skipSpace()
        local q = byte(t, self.i)
        if q ~= 34 and q ~= 39 then fail(t, self.i, "the value of " .. aname .. " must be in quotes") end
        local e = find(t, q == 34 and '"' or "'", self.i + 1, true)
        if not e then fail(t, self.i, "the value of " .. aname .. " is not closed") end
        local rawv = sub(t, self.i + 1, e - 1)
        local bad = find(rawv, "<", 1, true)
        if bad then fail(t, self.i + bad, "'<' is not allowed in an attribute value") end
        if find(rawv, "&", 1, true) then el.attrs[aname] = decode(t, rawv, self.i + 1) else el.attrs[aname] = norm(rawv) end
        el.attrOrder[#el.attrOrder + 1] = aname
        self.i = e + 1
      end
      if #stack > 0 then
        local kids = stack[#stack].children
        kids[#kids + 1] = el
      else
        self.root = el
      end
      if not selfClosed then stack[#stack + 1] = el end
    end
  end
  if self.i > n and #stack > 0 then fail(t, n + 1, "the element <" .. stack[#stack].name .. "> is not closed") end
  if self.i > n and self.root == nil then fail(t, n + 1, "there is no root element") end
  return true
end

-- ---------------------------------------------------------------------------------------------
-- The public readers.

--- Reads XML text into the neutral DOM with the portable scanner, ignoring any host parser.
--- The DOM is `{ name, attrs, attrOrder, children, text, line, col }`: `attrs` maps names to values,
--- `attrOrder` lists them in document order, `children` holds element tables and text tables
--- (`{ text = "..." }`) in document order, `text` is the element's own text, and `line` and `col` are
--- where its start tag begins (lines from 1, columns in UTF-8 bytes from 1).
--- @param text string The XML.
--- @return table The root element.
--- @raise `BAD_XML` with `line` and `col`.
--- @usage local dom = cairn.xml.parseScript('<layout id="a"><label text="hi"/></layout>')
function M.parseScript(text)
  local s = M.Scanner(text)
  s:run(0)
  return s:result()
end

local native = nil

--- Installs a parser from the script's own host (a function taking the text and returning the neutral DOM, or
--- raising an error table with `line` and `col`). It takes the place of `abi.xml`. Pass nil to remove it.
--- For example, MUSHclient's `utils.xmlread` can be wrapped to return this shape (docs/layout.md).
--- @param fn function|nil The parser.
--- @usage cairn.xml.useNative(function(text) return myConvert(utils.xmlread(text)) end)
function M.useNative(fn)
  native = fn
end

local function shapeOk(r)
  return type(r) == "table" and type(r.name) == "string" and type(r.attrs) == "table" and type(r.children) == "table"
end

--- Reads XML text into the neutral DOM. A parser installed with `useNative`, or the host's own
--- (`abi.xml.parse`, a proposed ABI entry), parses natively; otherwise the portable scanner is used. All
--- return the same DOM.
--- @param text string The XML.
--- @return table The root element.
--- @raise `BAD_XML` with `line` and `col`.
--- @usage local dom = cairn.xml.parse('<layout id="a"><label text="hi"/></layout>')
function M.parse(text)
  local fn = native or (abi.xml and abi.xml.parse)
  if fn then
    local ok, r = pcall(fn, text)
    if not ok then
      if type(r) == "table" then error(M.XmlError(tostring(r.message or r), tonumber(r.line) or 1, tonumber(r.col) or 1), 0) end
      error(M.XmlError(tostring(r), 1, 1), 0)
    end
    if shapeOk(r) then return r end
    error(M.XmlError("the host's XML parser returned an unknown shape", 1, 1), 0)
  end
  return M.parseScript(text)
end

return M
