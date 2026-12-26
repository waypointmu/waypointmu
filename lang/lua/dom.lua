-- SPDX-License-Identifier: GPL-3.0-or-later
-- The objects of the global "dom" (abi/dom.go, ui/dom). The tree is Go's; a node here is its
-- document and number. Listeners are the script's own functions and stay here.
local rawCreate, rawCall, rawCallback, report = ...
local setmetatable, rawset, rawget, type, ipairs, pcall, tostring, select, error =
	setmetatable, rawset, rawget, type, ipairs, pcall, tostring, select, error

local docs, dispatcher = {}, nil
local nodeMethods, docMethods = {}, {}
local nodeMT, docMT = {}, {}

local readable, writable = {}, {}
for _, p in ipairs({ "nodeType", "nodeName", "tagName", "localName", "childElementCount", "isConnected", "outerHTML",
	"scrollHeight", "parentNode", "parentElement", "childNodes", "children", "firstChild", "lastChild",
	"firstElementChild", "lastElementChild", "nextSibling", "previousSibling", "nextElementSibling",
	"previousElementSibling" }) do
	readable[p] = true
end
for _, p in ipairs({ "id", "className", "title", "name", "type", "src", "href", "alt", "placeholder", "htmlFor", "role",
	"checked", "disabled", "hidden", "selected", "data", "nodeValue", "textContent", "innerText", "innerHTML", "value",
	"scrollTop" }) do
	readable[p], writable[p] = true, true
end
local handlers = { onclick = "click", onchange = "change", oninput = "input", onsubmit = "submit" }

local function call(doc, node, op, ...)
	local args = {}
	for i = 1, select("#", ...) do
		local a = select(i, ...)
		local mt = type(a) == "table" and rawget(a, "_doc") and true
		if mt then
			if rawget(a, "_doc") ~= doc then error("the node belongs to another document", 3) end
			a = { ["$n"] = rawget(a, "_id") }
		elseif type(a) == "table" then
			a = tostring(a)
		elseif a == nil then
			a = false
		end
		args[i] = a
	end
	local r = rawCall(rawget(doc, "_n"), node, op, args)
	local nodes = rawget(doc, "_nodes")
	for _, id in ipairs(r.f or {}) do nodes[id] = nil end
	local function wrap(id)
		local n = nodes[id]
		if not n then
			n = setmetatable({ _doc = doc, _id = id, _on = {} }, nodeMT)
			nodes[id] = n
		end
		return n
	end
	if r.n ~= nil then return wrap(r.n) end
	if r.l ~= nil then
		local out = {}
		for i, id in ipairs(r.l) do out[i] = wrap(id) end
		return out
	end
	return r.v
end

-- events

local function listening(t, kind)
	local doc = rawget(t, "_doc") or t
	local on = rawget(t, "_on")[kind]
	local own = rawget(t, "_h_" .. kind)
	call(doc, rawget(t, "_id"), "listen", kind, (on ~= nil and #on > 0) or own ~= nil)
end

local function addListener(t, kind, fn, options)
	if type(fn) ~= "function" then return end
	local all = rawget(t, "_on")
	local list = all[kind] or {}
	for _, l in ipairs(list) do
		if l.fn == fn then return end
	end
	list[#list + 1] = { fn = fn, once = type(options) == "table" and options.once or false }
	all[kind] = list
	listening(t, kind)
end

local function removeListener(t, kind, fn)
	local all = rawget(t, "_on")
	local out = {}
	for _, l in ipairs(all[kind] or {}) do
		if l.fn ~= fn then out[#out + 1] = l end
	end
	all[kind] = #out > 0 and out or nil
	listening(t, kind)
end

local function fire(t, event)
	event.currentTarget = t
	local list = {}
	for _, l in ipairs(rawget(t, "_on")[event.type] or {}) do list[#list + 1] = l end
	local own = rawget(t, "_h_" .. event.type)
	if own then list[#list + 1] = { fn = own } end
	for _, l in ipairs(list) do
		if l.once then removeListener(t, event.type, l.fn) end
		local ok, res = pcall(l.fn, event)
		if not ok then report(tostring(res)) elseif res == false then event:preventDefault() end
		if event._now then break end
	end
end

local function newEvent(kind, target, detail)
	local e = { type = kind, target = target, detail = detail, defaultPrevented = false }
	function e:preventDefault() self.defaultPrevented = true end
	function e:stopPropagation() self._stop = true end
	function e:stopImmediatePropagation() self._stop, self._now = true, true end
	return e
end

local function bubble(doc, id, event)
	if id ~= 0 then
		for _, n in ipairs(call(doc, id, "path")) do
			fire(n, event)
			if event._stop then return end
		end
	end
	fire(doc, event)
end

local function dispatch(doc, id, name, value)
	local ok, node = pcall(function()
		if value ~= nil and name == "change" then call(doc, id, "input", value) end
		call(doc, id, "get", "nodeType")
		return call(doc, id, "path")[1]
	end)
	if not ok then return end
	local function send(kind, target)
		local e = newEvent(kind, target)
		bubble(doc, rawget(target, "_id"), e)
		return not e.defaultPrevented
	end
	if name == "click" then
		if send("click", node) then
			local form = call(doc, id, "form", "submit")
			if form then send("submit", form) end
		end
	elseif name == "change" then
		if node.type == "checkbox" or node.type == "radio" then send("click", node) end
		send("input", node)
		send("change", node)
	elseif name == "submit" then
		local e = newEvent("keydown", node)
		e.key = "Enter"
		bubble(doc, id, e)
		local form = call(doc, id, "form", "")
		if form and not e.defaultPrevented then send("submit", form) end
	end
end

local function callbackId()
	if not dispatcher then
		local ok, id = pcall(function()
			return rawCallback(function(e)
				local a = e and e.args
				local d = a and docs[a.doc]
				if d then dispatch(d, a.node, e.name, e.value) end
			end)
		end)
		if not ok or type(id) ~= "string" then return "" end
		dispatcher = id
	end
	return dispatcher
end

-- nodes

local function node(self, op, ...) return call(rawget(self, "_doc"), rawget(self, "_id"), op, ...) end

for _, m in ipairs({ "getAttribute", "setAttribute", "hasAttribute", "removeAttribute", "toggleAttribute",
	"getAttributeNames", "querySelector", "querySelectorAll", "getElementsByClassName", "getElementsByTagName",
	"matches", "closest", "contains", "appendChild", "insertBefore", "removeChild", "replaceChild", "remove",
	"append", "prepend", "replaceChildren", "before", "after", "replaceWith", "insertAdjacentHTML",
	"insertAdjacentElement", "insertAdjacentText", "cloneNode" }) do
	nodeMethods[m] = function(self, ...) return node(self, m, ...) end
end
function nodeMethods:scrollIntoView() node(self, "scrollIntoView") end
nodeMethods.addEventListener = addListener
nodeMethods.removeEventListener = removeListener
function nodeMethods:click() dispatch(rawget(self, "_doc"), rawget(self, "_id"), "click") end
function nodeMethods:focus() end
function nodeMethods:blur() end
function nodeMethods:getBoundingClientRect()
	error("getBoundingClientRect: a dom document is not laid out or measured", 2)
end
function nodeMethods:dispatchEvent(event)
	local e = newEvent(tostring(event and event.type), self, event and event.detail)
	bubble(rawget(self, "_doc"), rawget(self, "_id"), e)
	return not e.defaultPrevented
end

local classMethods = {
	add = function(self, ...) node(self._el, "classAdd", ...) end,
	remove = function(self, ...) node(self._el, "classRemove", ...) end,
	toggle = function(self, c, on)
		if on == nil then return node(self._el, "classToggle", c) end
		return node(self._el, "classToggle", c, on and true or false)
	end,
	contains = function(self, c) return node(self._el, "classContains", c) end,
	replace = function(self, a, b) return node(self._el, "classReplace", a, b) end,
	item = function(self, i) return node(self._el, "classes")[i + 1] end,
}
local classMT = {
	__index = function(self, k)
		if k == "length" then return #node(self._el, "classes") end
		if k == "value" then return node(self._el, "get", "className") end
		if type(k) == "number" then return node(self._el, "classes")[k] end
		return classMethods[k]
	end,
	__len = function(self) return #node(self._el, "classes") end,
}

local styleMethods = {
	setProperty = function(self, k, v) node(rawget(self, "_el"), "styleSet", k, v == nil and "" or tostring(v)) end,
	getPropertyValue = function(self, k) return node(rawget(self, "_el"), "styleGet", k) end,
	removeProperty = function(self, k)
		local was = node(rawget(self, "_el"), "styleGet", k)
		node(rawget(self, "_el"), "styleSet", k, "")
		return was
	end,
}
local styleMT = {
	__index = function(self, k)
		if k == "cssText" then return node(rawget(self, "_el"), "getAttribute", "style") or "" end
		if styleMethods[k] then return styleMethods[k] end
		if type(k) == "string" then return node(rawget(self, "_el"), "styleGet", k) end
	end,
	__newindex = function(self, k, v)
		if k == "cssText" then
			node(rawget(self, "_el"), "setAttribute", "style", tostring(v))
		else
			styleMethods.setProperty(self, k, v)
		end
	end,
}

local datasetMT = {
	__index = function(self, k) return node(rawget(self, "_el"), "dataGet", k) end,
	__newindex = function(self, k, v)
		if v == nil then
			node(rawget(self, "_el"), "dataDelete", k)
		else
			node(rawget(self, "_el"), "dataSet", k, tostring(v))
		end
	end,
}

nodeMT.__index = function(self, k)
	if nodeMethods[k] then return nodeMethods[k] end
	if readable[k] then return node(self, "get", k) end
	if k == "ownerDocument" then return rawget(self, "_doc") end
	if k == "classList" then return setmetatable({ _el = self }, classMT) end
	if k == "style" then return setmetatable({ _el = self }, styleMT) end
	if k == "dataset" then return setmetatable({ _el = self }, datasetMT) end
	if handlers[k] then return rawget(self, "_h_" .. handlers[k]) end
	return nil
end
nodeMT.__newindex = function(self, k, v)
	if writable[k] then
		if v == nil then v = "" elseif type(v) == "table" then v = tostring(v) end
		node(self, "set", k, v)
	elseif k == "style" then
		node(self, "setAttribute", "style", tostring(v))
	elseif handlers[k] then
		rawset(self, "_h_" .. handlers[k], type(v) == "function" and v or nil)
		listening(self, handlers[k])
	elseif readable[k] then
		error(k .. " cannot be set", 2)
	else
		rawset(self, k, v)
	end
end

-- documents

for _, m in ipairs({ "createElement", "createTextNode", "createDocumentFragment", "getElementById", "querySelector",
	"querySelectorAll", "getElementsByClassName", "getElementsByTagName", "contains" }) do
	docMethods[m] = function(self, ...) return call(self, 0, m, ...) end
end
function docMethods:compile() return call(self, 0, "compile", callbackId()) end
function docMethods:changes() return call(self, 0, "changes") end
function docMethods:unsupported() return call(self, 0, "unsupported") end
function docMethods:close()
	call(self, 0, "close")
	rawset(self, "_nodes", {})
	rawset(self, "_on", {})
	docs[rawget(self, "_n")] = nil
end
function docMethods:getComputedStyle(el)
	return setmetatable({ getPropertyValue = function(_, k) return node(el, "computed", k) or "" end }, {
		__index = function(_, k) return node(el, "computed", k) or "" end,
	})
end
docMethods.addEventListener = addListener
docMethods.removeEventListener = removeListener

docMT.__index = function(self, k)
	if docMethods[k] then return docMethods[k] end
	if k == "body" or k == "head" or k == "documentElement" then return call(self, 0, "get", k) end
	if k == "nodeType" then return 9 end
	if handlers[k] then return rawget(self, "_h_" .. handlers[k]) end
	return nil
end
docMT.__newindex = function(self, k, v)
	if handlers[k] then
		rawset(self, "_h_" .. handlers[k], type(v) == "function" and v or nil)
		listening(self, handlers[k])
	else
		rawset(self, k, v)
	end
end

return function(markup, options)
	local id = rawCreate(markup, options)
	local d = setmetatable({ _n = id, _id = 0, _nodes = {}, _on = {} }, docMT)
	docs[id] = d
	return d
end
