-- k <target>  ->  kill <target>
wpmu.alias{match = "k *", fn = function(m) wpmu.send("kill " .. m[1]) end}
