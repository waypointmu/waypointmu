// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"
	"testing"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

// TestLoadFixesGenericFor: gopher-lua v1.1.2 can leave a stale control value in a generic for
// with two expressions (luassert's deepcompare hit it: the loop never ran and every table compared
// equal). Load pads the list with nil.
func TestLoadFixesGenericFor(t *testing.T) {
	src := `
local function cmp(t1, t2, ignore_mt, cycles, thresh1, thresh2)
  if type(t1) ~= 'table' or type(t2) ~= 'table' then return t1 == t2 end
  local mt1 = getmetatable(t1)
  local mt2 = getmetatable(t2)
  if mt1 and mt1 == mt2 and mt1.__eq then
    if not ignore_mt then return t1 == t2 end
  else
    if rawequal(t1, t2) then return true end
  end
  cycles = cycles or {{}, {}}
  thresh1, thresh2 = (thresh1 or 1), (thresh2 or 1)
  cycles[1][t1] = (cycles[1][t1] or 0)
  cycles[2][t2] = (cycles[2][t2] or 0)
  if cycles[1][t1] == 1 or cycles[2][t2] == 1 then
    thresh1 = cycles[1][t1] + 1
    thresh2 = cycles[2][t2] + 1
  end
  if cycles[1][t1] > thresh1 and cycles[2][t2] > thresh2 then return true end
  cycles[1][t1] = cycles[1][t1] + 1
  cycles[2][t2] = cycles[2][t2] + 1
  for k1, v1 in next, t1 do
    local v2 = t2[k1]
    if v2 == nil then return false end
    local same = cmp(v1, v2, nil, cycles, thresh1, thresh2)
    if not same then return false end
  end
  return true
end
local n = "3"
local c = 0
for i = 1, n do c = c + 1 end
return cmp({"a"}, {"b"}), c`
	L := glua.NewState()
	defer L.Close()
	fn, err := Load(L, strings.NewReader(src), "=test")
	if err != nil {
		t.Fatal(err)
	}
	L.Push(fn)
	L.Call(0, 2)
	if got := L.Get(-2); got != glua.LFalse {
		t.Errorf("cmp({a},{b}) = %v, want false", got)
	}
	if got := L.Get(-1); got != glua.LNumber(3) {
		t.Errorf("numeric for with a string bound ran %v times, want 3", got)
	}
	if _, err := Load(L, strings.NewReader("for x in"), "=bad"); err == nil {
		t.Error("syntax error not reported")
	}
}

func TestLoadMultipleAssignment(t *testing.T) {
	src := `
local a, b = 1, 2
a, b = b, a + b
local c, d = 1, 2
c, d = nil, c
local t, k = {}, 1
t[k], k = "x", 2
local p, q = 1, 2
local function swap() p, q = q, p end
swap()
return a .. b .. tostring(c) .. d .. t[1] .. k .. p .. q .. tostring(1e999 == 1/0 and -1e999 == -1/0)`
	L := glua.NewState()
	defer L.Close()
	fn, err := Load(L, strings.NewReader(src), "=test")
	if err != nil {
		t.Fatal(err)
	}
	L.Push(fn)
	L.Call(0, 1)
	if got := L.Get(-1).String(); got != "23nil1x221true" {
		t.Errorf("got %s, want 23nil1x221", got)
	}
}
