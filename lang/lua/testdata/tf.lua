-- Hand a line to the TF engine.
wpmu.trigger{match = "* arrives.", fn = function(m)
  wpmu.tf("/echo -aB Welcome, " .. m[1] .. "!")
end}
