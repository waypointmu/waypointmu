package engine

// SetScreenReader says whether games are told the player uses a screen reader (MTTS bit 64). New
// connections carry it from the start; live ones are told through NEW-ENVIRON (an INFO) when the game
// negotiated it, and the next connection otherwise (TTYPE cannot be pushed).
func (e *Engine) SetScreenReader(on bool) {
	if e.screenReader.Swap(on) == on {
		return
	}
	_ = e.Do(func() {
		for _, s := range e.sessions {
			if s.conn != nil {
				s.conn.SetScreenReader(on)
			}
		}
	})
}
