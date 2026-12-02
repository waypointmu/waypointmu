-- Gag channel spam, but still count it.
wpmu.trigger{
  match = "^<Spam> ",
  regex = true,
  gag = true,
  fn = function(m)
    wpmu.var.set("spam_count", wpmu.var.get("spam_count", 0) + 1)
  end,
}
