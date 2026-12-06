// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
)

// The easing vocabulary of GMCP+ section 3.2.17, version 1. The curves are fixed by the cairn
// version and match cairn-js's src/ease.ts number for number: the constants and the operations
// are written in the same order, so the results agree to the last bit where the platform's
// pow, sin and cos agree.

// EaseFn maps progress t from 0 to 1 to an eased value.
type EaseFn func(t float64) float64

// DefaultEase is the easing of a tween that names none (section 3.2.17).
const DefaultEase = "outCubic"

var (
	pi = math.Pi
	c1 = 1.70158
	c2 = c1 * 1.525
	c3 = c1 + 1
	c4 = (2 * pi) / 3
	c5 = (2 * pi) / 4.5
	// d is the bounce's divisor, kept a variable so 1/d and 2/d round as they do in ease.ts.
	bounceD = 2.75
)

func outBounce(t float64) float64 {
	const n = 7.5625
	d := bounceD
	if t < 1/d {
		return n * t * t
	}
	if t < 2/d {
		t -= 1.5 / d
		return n*t*t + 0.75
	}
	if t < 2.5/d {
		t -= 2.25 / d
		return n*t*t + 0.9375
	}
	t -= 2.625 / d
	return n*t*t + 0.984375
}

// in is the "in" form of each family, out its mirror and inOut the symmetric form.
var easeIn = map[string]EaseFn{
	"Quad":    func(t float64) float64 { return t * t },
	"Cubic":   func(t float64) float64 { return t * t * t },
	"Quart":   func(t float64) float64 { return math.Pow(t, 4) },
	"Quint":   func(t float64) float64 { return math.Pow(t, 5) },
	"Sine":    func(t float64) float64 { return 1 - math.Cos((t*pi)/2) },
	"Expo":    func(t float64) float64 { return expoIn(t) },
	"Circ":    func(t float64) float64 { return 1 - math.Sqrt(1-t*t) },
	"Back":    func(t float64) float64 { return c3*t*t*t - c1*t*t },
	"Elastic": func(t float64) float64 { return elasticIn(t) },
	"Bounce":  func(t float64) float64 { return 1 - outBounce(1-t) },
}

func expoIn(t float64) float64 {
	if t == 0 {
		return 0
	}
	return math.Pow(2, 10*t-10)
}

func elasticIn(t float64) float64 {
	if t == 0 || t == 1 {
		return t
	}
	return -(math.Pow(2, 10*t-10)) * math.Sin((t*10-10.75)*c4)
}

var easeOut = map[string]EaseFn{
	"Quad":  func(t float64) float64 { return 1 - (1-t)*(1-t) },
	"Cubic": func(t float64) float64 { return 1 - math.Pow(1-t, 3) },
	"Quart": func(t float64) float64 { return 1 - math.Pow(1-t, 4) },
	"Quint": func(t float64) float64 { return 1 - math.Pow(1-t, 5) },
	"Sine":  func(t float64) float64 { return math.Sin((t * pi) / 2) },
	"Expo": func(t float64) float64 {
		if t == 1 {
			return 1
		}
		return 1 - math.Pow(2, -10*t)
	},
	"Circ":    func(t float64) float64 { return math.Sqrt(1 - (t-1)*(t-1)) },
	"Back":    func(t float64) float64 { return 1 + c3*math.Pow(t-1, 3) + c1*(t-1)*(t-1) },
	"Elastic": func(t float64) float64 { return elasticOut(t) },
	"Bounce":  outBounce,
}

func expoOut(t float64) float64 {
	if t == 1 {
		return 1
	}
	return 1 - math.Pow(2, -10*t)
}

func elasticOut(t float64) float64 {
	if t == 0 || t == 1 {
		return t
	}
	return math.Pow(2, -10*t)*math.Sin((t*10-0.75)*c4) + 1
}

var easeInOut = map[string]EaseFn{
	"Quad": func(t float64) float64 {
		if t < 0.5 {
			return 2 * t * t
		}
		return 1 - math.Pow(-2*t+2, 2)/2
	},
	"Cubic": func(t float64) float64 {
		if t < 0.5 {
			return 4 * t * t * t
		}
		return 1 - math.Pow(-2*t+2, 3)/2
	},
	"Quart": func(t float64) float64 {
		if t < 0.5 {
			return 8 * math.Pow(t, 4)
		}
		return 1 - math.Pow(-2*t+2, 4)/2
	},
	"Quint": func(t float64) float64 {
		if t < 0.5 {
			return 16 * math.Pow(t, 5)
		}
		return 1 - math.Pow(-2*t+2, 5)/2
	},
	"Sine": func(t float64) float64 { return -(math.Cos(pi*t) - 1) / 2 },
	"Expo": func(t float64) float64 {
		switch {
		case t == 0:
			return 0
		case t == 1:
			return 1
		case t < 0.5:
			return math.Pow(2, 20*t-10) / 2
		}
		return (2 - math.Pow(2, -20*t+10)) / 2
	},
	"Circ": func(t float64) float64 {
		if t < 0.5 {
			return (1 - math.Sqrt(1-math.Pow(2*t, 2))) / 2
		}
		return (math.Sqrt(1-math.Pow(-2*t+2, 2)) + 1) / 2
	},
	"Back": func(t float64) float64 {
		if t < 0.5 {
			return (math.Pow(2*t, 2) * ((c2+1)*2*t - c2)) / 2
		}
		return (math.Pow(2*t-2, 2)*((c2+1)*(t*2-2)+c2) + 2) / 2
	},
	"Elastic": func(t float64) float64 {
		switch {
		case t == 0 || t == 1:
			return t
		case t < 0.5:
			return -(math.Pow(2, 20*t-10) * math.Sin((20*t-11.125)*c5)) / 2
		}
		return (math.Pow(2, -20*t+10)*math.Sin((20*t-11.125)*c5))/2 + 1
	},
	"Bounce": func(t float64) float64 {
		if t < 0.5 {
			return (1 - outBounce(1-2*t)) / 2
		}
		return (1 + outBounce(2*t-1)) / 2
	},
}

var (
	stepsRe  = regexp.MustCompile(`^steps\((\d+)\)$`)
	cubicRe  = regexp.MustCompile(`^cubic\(([-\d.]+),([-\d.]+),([-\d.]+),([-\d.]+)\)$`)
	families = []string{"Quad", "Cubic", "Quart", "Quint", "Sine", "Expo", "Circ", "Back", "Elastic", "Bounce"}
)

// Easings is every named easing in the version-1 vocabulary (steps and cubic are parsed).
var Easings = func() map[string]EaseFn {
	m := map[string]EaseFn{"linear": func(t float64) float64 { return t }, "smooth": func(t float64) float64 { return t * t * (3 - 2*t) }}
	for _, f := range families {
		m["in"+f] = easeIn[f]
		m["out"+f] = easeOut[f]
		m["inOut"+f] = easeInOut[f]
	}
	return m
}()

// Ease returns the curve for an easing name: a name of Easings, steps(n) with n from 1 to 100,
// or cubic(x1,y1,x2,y2) with the x values from 0 to 1. "" is DefaultEase. Any other name is an
// error: it is never replaced by another curve (section 3.2.17).
func Ease(name string) (EaseFn, error) {
	if name == "" {
		name = DefaultEase
	}
	if f, ok := Easings[name]; ok {
		return f, nil
	}
	if m := stepsRe.FindStringSubmatch(name); m != nil {
		n, _ := strconv.Atoi(m[1])
		if n < 1 || n > 100 {
			return nil, fmt.Errorf("wm: steps(n) needs n from 1 to 100: %s", name)
		}
		return func(t float64) float64 { return math.Min(1, math.Floor(t*float64(n))/float64(n)) }, nil
	}
	if m := cubicRe.FindStringSubmatch(name); m != nil {
		var v [4]float64
		for i := range v {
			f, err := strconv.ParseFloat(m[i+1], 64)
			if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
				return nil, fmt.Errorf("wm: cubic() needs four numbers: %s", name)
			}
			v[i] = f
		}
		if v[0] < 0 || v[0] > 1 || v[2] < 0 || v[2] > 1 {
			return nil, fmt.Errorf("wm: cubic() x values must be 0..1: %s", name)
		}
		return cubicBezier(v[0], v[1], v[2], v[3]), nil
	}
	return nil, fmt.Errorf("wm: unknown easing: %s", name)
}

// cubicBezier is a cubic Bézier easing, solved for x by bisection as in ease.ts.
func cubicBezier(x1, y1, x2, y2 float64) EaseFn {
	bx := func(s float64) float64 {
		return 3*(1-s)*(1-s)*s*x1 + 3*(1-s)*s*s*x2 + s*s*s
	}
	by := func(s float64) float64 {
		return 3*(1-s)*(1-s)*s*y1 + 3*(1-s)*s*s*y2 + s*s*s
	}
	return func(t float64) float64 {
		if t <= 0 {
			return 0
		}
		if t >= 1 {
			return 1
		}
		lo, hi := 0.0, 1.0
		for range 40 {
			mid := (lo + hi) / 2
			if bx(mid) < t {
				lo = mid
			} else {
				hi = mid
			}
		}
		return by((lo + hi) / 2)
	}
}
