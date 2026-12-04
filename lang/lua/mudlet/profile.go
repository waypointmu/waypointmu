// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

// The profile's own data (getProfileInformation, setProfileInformation, clearProfileInformation,
// getProfiles). Mudlet keeps a profile's description in a "description" file in the profile's
// folder; here that folder is the world's Mudlet file area, so the file is /profile/description,
// written through the world's vfs folder. A world's scripts see their own profile only: another
// world's folder is outside the sandbox, so every other name answers Mudlet's "does not exist",
// and getProfiles lists this world alone. WaypointMU ships no game catalogue, so there is no
// built-in blurb to fall back on.

const descriptionFile = "description"

// profileName matches name to this world's profile, ignoring case as Mudlet's
// getCanonicalProfileName does.
func (m *Layer) profileMatches(name string) bool { return strings.EqualFold(name, m.opts.Profile) }

func (m *Layer) description() string {
	if m.opts.Home == nil {
		return ""
	}
	b, err := m.opts.Home.ReadFile(descriptionFile)
	if err != nil {
		return ""
	}
	return string(b)
}

func (m *Layer) installProfileData() {
	m.fn("getProfileInformation", func(L *glua.LState) int {
		if L.GetTop() > 0 {
			name := strArg(L, "getProfileInformation", 1, "profile name")
			if name == "" {
				return warn(L, false, "getProfileInformation: profile name cannot be empty")
			}
			if !m.profileMatches(name) {
				return warn(L, false, "getProfileInformation: profile '%s' does not exist", name)
			}
		}
		L.Push(glua.LString(m.description()))
		return 1
	})
	write := func(L *glua.LState, text string) int {
		if m.opts.Home == nil {
			return warn(L, false, "this world has no Mudlet file area")
		}
		if err := m.opts.Home.WriteFile(descriptionFile, []byte(text)); err != nil {
			return warn(L, false, "%s", err.Error())
		}
		return pushTrue(L)
	}
	m.fn("setProfileInformation", func(L *glua.LState) int {
		if L.GetTop() <= 1 {
			return write(L, strArg(L, "setProfileInformation", 1, "text"))
		}
		name := strArg(L, "setProfileInformation", 1, "profile name")
		text := strArg(L, "setProfileInformation", 2, "text")
		if !m.profileMatches(name) {
			return warn(L, false, "profile '%s' does not exist", name)
		}
		return write(L, text)
	})
	m.fn("clearProfileInformation", func(L *glua.LState) int {
		if L.GetTop() > 0 {
			name := strArg(L, "clearProfileInformation", 1, "profile name")
			if !m.profileMatches(name) {
				return warn(L, false, "profile '%s' does not exist", name)
			}
		}
		return write(L, "")
	})
	m.fn("getProfiles", func(L *glua.LState) int {
		t := L.NewTable()
		p := L.NewTable()
		p.RawSetString("description", glua.LString(m.description()))
		p.RawSetString("loaded", glua.LTrue)
		p.RawSetString("connected", glua.LBool(m.online))
		t.RawSetString(m.opts.Profile, p)
		L.Push(t)
		return 1
	})
}
