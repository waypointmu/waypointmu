-- Auto-heal: cast a heal spell when HP drops below a threshold.
local threshold = 0.4

wpmu.trigger{
  match = "^HP: (\\d+)/(\\d+)",
  regex = true,
  fn = function(m)
    local hp, max = tonumber(m[1]), tonumber(m[2])
    wpmu.var.set("hp", hp)
    if hp / max < threshold and wpmu.now() - (wpmu.var.get("last_heal", 0)) > 3 then
      wpmu.var.set("last_heal", wpmu.now())
      wpmu.send("cast heal")
    end
  end,
}
