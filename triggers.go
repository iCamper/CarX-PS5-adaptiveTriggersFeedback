package main

import "math"

// ---------- DualSense trigger effect encoding ----------
// Each trigger takes 11 bytes: a mode, then parameters. The travel is split
// into 10 zones, each with a strength of 0 (nothing) to 8 (strongest).

type Effect [11]byte
type Zones [10]int

func effectOff() Effect { return Effect{0x05} }

func packZones(e *Effect, z Zones) bool {
	var active uint16
	var force uint32
	for i, s := range z {
		if s <= 0 {
			continue
		}
		if s > 8 {
			s = 8
		}
		active |= 1 << i
		force |= uint32(s-1) << (3 * i)
	}
	e[1], e[2] = byte(active), byte(active>>8)
	e[3], e[4], e[5], e[6] = byte(force), byte(force>>8), byte(force>>16), byte(force>>24)
	return active != 0
}

// resist pushes back against the finger.
func resist(z Zones) Effect {
	e := Effect{0x21}
	if !packZones(&e, z) {
		return effectOff()
	}
	return e
}

// buzz shakes the trigger at hz.
func buzz(z Zones, hz int) Effect {
	e := Effect{0x26}
	if hz <= 0 || !packZones(&e, z) {
		return effectOff()
	}
	if hz > 120 {
		hz = 120
	}
	e[9] = byte(hz)
	return e
}

func flat(from, strength int) Zones {
	var z Zones
	for i := range z {
		if i >= from {
			z[i] = strength
		}
	}
	return z
}

// ramp goes from lo at the top of the travel to hi at the bottom.
func ramp(from int, lo, hi float64) Zones {
	var z Zones
	for i := from; i < 10; i++ {
		t := float64(i-from) / float64(9-from)
		z[i] = int(math.Round(lo + (hi-lo)*t))
	}
	return z
}

func (z Zones) scale(k float64) Zones {
	for i := range z {
		if z[i] > 0 {
			z[i] = int(math.Round(math.Min(8, float64(z[i])*k)))
		}
	}
	return z
}

func quant(v, step float64) int { return int(math.Round(v/step) * step) }

func clamp(v, a, b float64) float64 { return math.Max(a, math.Min(b, v)) }

// EffectView is an effect unpacked for drawing.
type EffectView struct {
	Kind  string `json:"kind"` // off, push or buzz
	Zones Zones  `json:"zones"`
	Hz    int    `json:"hz"`
}

func (e Effect) view() EffectView {
	v := EffectView{Kind: "off"}
	switch e[0] {
	case 0x21:
		v.Kind = "push"
	case 0x26:
		v.Kind, v.Hz = "buzz", int(e[9])
	default:
		return v
	}
	active := uint16(e[1]) | uint16(e[2])<<8
	force := uint32(e[3]) | uint32(e[4])<<8 | uint32(e[5])<<16 | uint32(e[6])<<24
	for i := range v.Zones {
		if active>>i&1 == 1 {
			v.Zones[i] = int(force>>(3*i)&7) + 1
		}
	}
	return v
}
