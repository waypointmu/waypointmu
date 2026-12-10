// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"fmt"
	"math"
)

// Apply merges a patch (scene_set's table, decoded from JSON) into the scene. A patch is partial: only the keys it
// names change, and a contact or marker merges key by key, so a data-rate update sends only what moved. A key set to
// false (or null) removes its contact, marker or label. A refused patch changes nothing and says why: the whole patch
// is checked on a copy first.
func (s *Scene) Apply(patch map[string]any) error {
	next := s.clone()
	for k, v := range patch {
		var err error
		switch k {
		case "own":
			err = next.applyOwn(v)
		case "view":
			err = next.applyView(v)
		case "contacts":
			err = next.applyContacts(v)
		case "markers":
			err = next.applyMarkers(v)
		case "labels":
			err = next.applyLabels(v)
		case "target":
			switch t := v.(type) {
			case nil, bool:
				next.Target = ""
			case string:
				next.Target = t
			default:
				err = fmt.Errorf("scene: target must be a key or false")
			}
		default:
			// unknown keys are ignored: the format grows
		}
		if err != nil {
			return err
		}
	}
	if err := next.Validate(); err != nil {
		return err
	}
	*s = *next
	return nil
}

func (s *Scene) clone() *Scene {
	c := *s
	c.Contacts = map[string]*SceneContact{}
	for k, v := range s.Contacts {
		cp := *v
		c.Contacts[k] = &cp
	}
	c.Markers = map[string]*SceneMarker{}
	for k, v := range s.Markers {
		cp := *v
		c.Markers[k] = &cp
	}
	c.Labels = map[string]string{}
	for k, v := range s.Labels {
		c.Labels[k] = v
	}
	return &c
}

// fields reads a table of numbers and strings; missing keys are absent, not zero.
type fields map[string]any

func asFields(v any, what string) (fields, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("scene: %s must be a table", what)
	}
	return m, nil
}

func (f fields) num(k string, dst *float64) error {
	v, ok := f[k]
	if !ok {
		return nil
	}
	n, ok := v.(float64)
	if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
		return fmt.Errorf("scene: %s must be a finite number", k)
	}
	*dst = n
	return nil
}

func (f fields) str(k string, dst *string) error {
	v, ok := f[k]
	if !ok {
		return nil
	}
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("scene: %s must be text", k)
	}
	*dst = s
	return nil
}

func (s *Scene) applyOwn(v any) error {
	f, err := asFields(v, "own")
	if err != nil {
		return err
	}
	for k, dst := range map[string]*float64{"x": &s.Own.X, "y": &s.Own.Y, "z": &s.Own.Z,
		"bearing": &s.Own.Bearing, "mark": &s.Own.Mark, "roll": &s.Own.Roll} {
		if err := f.num(k, dst); err != nil {
			return err
		}
	}
	return nil
}

func (s *Scene) applyView(v any) error {
	f, err := asFields(v, "view")
	if err != nil {
		return err
	}
	for k, dst := range map[string]*float64{"bearing": &s.View.Bearing, "mark": &s.View.Mark, "roll": &s.View.Roll,
		"frame_m": &s.View.FrameM, "fov_h": &s.View.FovH, "mag": &s.View.Mag} {
		if err := f.num(k, dst); err != nil {
			return err
		}
	}
	if s.View.FovH != 0 && (s.View.FovH < 1 || s.View.FovH > 179) {
		return fmt.Errorf("scene: fov_h %v outside 1..179", s.View.FovH)
	}
	return nil
}

func (s *Scene) applyContacts(v any) error {
	m, err := asFields(v, "contacts")
	if err != nil {
		return err
	}
	for key, cv := range m {
		if cv == nil || cv == false {
			delete(s.Contacts, key)
			continue
		}
		cf, err := asFields(cv, "contact "+key)
		if err != nil {
			return err
		}
		c := s.Contacts[key]
		if c == nil {
			c = &SceneContact{}
			s.Contacts[key] = c
		}
		if err := c.merge(cf); err != nil {
			return fmt.Errorf("contact %s: %w", key, err)
		}
	}
	return nil
}

func (c *SceneContact) merge(f fields) error {
	for k, dst := range map[string]*float64{"bearing": &c.Bearing, "mark": &c.Mark, "distance_m": &c.DistanceM,
		"size_m": &c.SizeM, "heading": &c.Heading, "mark_angle": &c.MarkAngle, "roll": &c.Roll,
		"facing_bearing": &c.FacingBearing, "facing_mark": &c.FacingMark} {
		if _, ok := f[k]; ok {
			if err := f.num(k, dst); err != nil {
				return err
			}
			switch k {
			case "heading":
				c.HasHeading = true
			case "facing_bearing":
				c.HasFacing = true
			}
		}
	}
	for k, dst := range map[string]*string{"model": &c.Model, "palette": &c.Palette, "kind": &c.Kind,
		"class": &c.Class, "faction": &c.Faction} {
		if err := f.str(k, dst); err != nil {
			return err
		}
	}
	if b, ok := f["body"].(map[string]any); ok {
		bf := fields(b)
		if err := bf.str("kind", &c.BodyKind); err != nil {
			return err
		}
		if err := bf.str("recipe", &c.BodyRecipe); err != nil {
			return err
		}
	}
	if d, ok := f["damage"].([]any); ok {
		c.Damage = c.Damage[:0]
		for _, z := range d {
			zs, ok := z.(string)
			if !ok {
				return fmt.Errorf("damage must be zone names")
			}
			c.Damage = append(c.Damage, zs)
		}
	}
	return nil
}

func (s *Scene) applyMarkers(v any) error {
	m, err := asFields(v, "markers")
	if err != nil {
		return err
	}
	for key, mv := range m {
		if mv == nil || mv == false {
			delete(s.Markers, key)
			continue
		}
		mf, err := asFields(mv, "marker "+key)
		if err != nil {
			return err
		}
		mk := s.Markers[key]
		if mk == nil {
			mk = &SceneMarker{}
			s.Markers[key] = mk
		}
		for k, dst := range map[string]*float64{"bearing": &mk.Bearing, "mark": &mk.Mark, "distance_m": &mk.DistanceM} {
			if err := mf.num(k, dst); err != nil {
				return fmt.Errorf("marker %s: %w", key, err)
			}
		}
		if err := mf.str("glyph", &mk.Glyph); err != nil {
			return err
		}
	}
	return nil
}

func (s *Scene) applyLabels(v any) error {
	m, err := asFields(v, "labels")
	if err != nil {
		return err
	}
	for key, lv := range m {
		if lv == nil || lv == false {
			delete(s.Labels, key)
			continue
		}
		str, ok := lv.(string)
		if !ok {
			return fmt.Errorf("scene: label %s must be text", key)
		}
		s.Labels[key] = str
	}
	return nil
}
