package main

import "math"

// Feel turns Motion into what the triggers do. This is the file to edit to
// change how the mod feels.
type Feel struct {
	hitUntil, landUntil  float64
	hitPower             int
	shiftUntil, revUntil float64
	airSince             float64
	spinning, locked     bool
	spin                 float64 // smoothed
	last                 float64
}

// Update takes time in seconds and pedal travel 0..1, and returns left (brake)
// and right (throttle) effects.
func (f *Feel) Update(now float64, m Motion, brake, gas float64, c Config) (l, r Effect, label string) {
	c = c.strength()
	r = resist(ramp(1, 1, 2).scale(c.Throttle))
	if !m.Live {
		*f = Feel{last: now}
		return resist(ramp(1, 1, 5).scale(c.Brake)), r, "basic"
	}
	dt := clamp(now-f.last, 0, 0.1)
	f.last = now
	label = "driving"

	// Crash and landing: both triggers.
	if m.Hit > c.HitThreshold {
		p := int(math.Round(clamp(3+(m.Hit-c.HitThreshold)/12, 3, 8)))
		if now > f.hitUntil || p > f.hitPower {
			f.hitPower = p
		}
		f.hitUntil = now + 0.12 + 0.025*float64(f.hitPower)
	}
	air := false
	if m.Air {
		if f.airSince == 0 {
			f.airSince = now
		}
		air = now-f.airSince > 0.12
	} else {
		if f.airSince > 0 && now-f.airSince > 0.25 {
			f.landUntil = now + 0.16
		}
		f.airSince = 0
	}
	if c.Hits > 0 && now < f.hitUntil {
		e := buzz(flat(0, f.hitPower).scale(c.Hits), 28)
		return e, e, "crash"
	}
	if c.Hits > 0 && now < f.landUntil {
		e := buzz(flat(0, 5).scale(c.Hits), 38)
		return e, e, "landing"
	}

	// Brake: stiffer with speed, judder when the front wheels lock.
	top := 4 + float64(quant(clamp(m.Speed/40, 0, 1)*4, 1))
	l = resist(ramp(1, 1, top).scale(c.Brake))
	f.locked = m.Lock && (brake > 0.3 || f.locked && brake > 0.15)
	if f.locked && c.Lock > 0 {
		l = buzz(flat(2, 4).scale(c.Lock), quant(clamp(10+m.Speed*0.5, 10, 30), 4))
		label = "wheels locked"
	}

	// Throttle, most important first.
	f.spin += (m.Spin - f.spin) * (1 - math.Exp(-dt/0.06))
	if f.spinning {
		f.spinning = f.spin > c.SpinStart*0.6 && gas > 0.05
	} else {
		f.spinning = f.spin > c.SpinStart && gas > 0.12
	}
	if m.Shift {
		f.shiftUntil = now + 0.09
	}
	if m.Rev && gas > 0.3 {
		f.revUntil = now + 0.12 // bridges the gaps as the limiter cuts in and out
	}
	switch {
	case now < f.shiftUntil && c.Shift > 0:
		r = buzz(flat(0, 6).scale(c.Shift), 25)
		label = "gear change"
	case now < f.revUntil && gas > 0.2 && c.Rev > 0:
		r = buzz(flat(1, 5).scale(c.Rev), 18)
		label = "rev limiter"
	case air && c.Air:
		r = effectOff()
		label = "airborne"
	case f.spinning && c.Spin > 0:
		k := clamp((f.spin-c.SpinStart)/18, 0, 1)
		r = buzz(flat(1, 1+int(math.Round(k*4))).scale(c.Spin), quant(28+k*32, 5))
		label = "wheelspin"
	}
	return
}

// preview plays one effect using the same rules as real driving, so what you
// feel in the settings window is what you get in the game.
func preview(name string, f *Feel, t, brake, gas float64, c Config) (l, r Effect, ok bool) {
	m := Motion{Live: true, Speed: 28}
	off := effectOff()
	switch name {
	case "brake_resistance":
		l, _, _ = f.Update(t, m, 0, 0, c)
		return l, off, t < 4
	case "throttle_resistance":
		_, r, _ = f.Update(t, m, 0, 0, c)
		return off, r, t < 4
	case "lockup_judder":
		m.Lock = true
		l, _, _ = f.Update(t, m, 1, 0, c)
		return l, off, t < 3
	case "wheelspin_buzz":
		// Builds up and dies away, like a long drift.
		m.Spin = c.SpinStart + 18*math.Sin(math.Pi*clamp(t/3.5, 0, 1))
		_, r, _ = f.Update(t, m, 0, 1, c)
		return off, r, t < 3.5
	case "rev_limiter":
		m.Rev = true
		_, r, _ = f.Update(t, m, 0, 1, c)
		return off, r, t < 2.5
	case "shift_kick":
		// Three quick gear changes.
		n := math.Mod(t, 0.7)
		m.Shift = n < 0.02
		_, r, _ = f.Update(t, m, 0, 0, c)
		if t >= f.shiftUntil {
			r = off
		}
		return off, r, t < 2.1
	case "crash_kick":
		return f.previewCrash(t, m, c)
	case "intensity":
		// A quick tour: stiff brake, wheelspin, rev limiter, crash.
		switch {
		case t < 2:
			l, _, _ = f.Update(t, m, 0, 0, c)
			return l, off, true
		case t < 4:
			m.Spin = c.SpinStart + 12
			_, r, _ = f.Update(t, m, 0, 1, c)
			return off, r, true
		case t < 5.5:
			m.Rev = true
			_, r, _ = f.Update(t, m, 0, 1, c)
			return off, r, true
		}
		return f.previewCrash(t-5.5, m, c)
	}
	return off, off, false
}

func (f *Feel) previewCrash(t float64, m Motion, c Config) (l, r Effect, ok bool) {
	if t < 0.1 {
		*f = Feel{}
		m.Hit = c.HitThreshold + 45
	}
	l, r, _ = f.Update(t, m, 0, 0, c)
	if t >= f.hitUntil {
		l, r = effectOff(), effectOff()
	}
	return l, r, t < 0.8
}
