-- Anti-idle every 5 minutes for the world a script was started in.
wpmu.on("connect", function(e)
  wpmu.timer{every = 300, fn = function() wpmu.send("") end}
end)
