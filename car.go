package main

import (
	"encoding/binary"
	"math"
)

type Vec [3]float64

func (a Vec) sub(b Vec) Vec     { return Vec{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func (a Vec) dot(b Vec) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func (a Vec) length() float64   { return math.Sqrt(a.dot(a)) }

// Car is one reading of a car's physics.
type Car struct {
	RPM, CutRPM           float64
	RevCut, Active        bool
	Gas, Brake, Handbrake float64
	Gear                  int // -1 reverse, 0 neutral, 1 first...
	Vel, Right, Fwd, Pos  Vec
	Wheel                 [4]float64 // tyre surface speed, m/s
	Ground                [4]bool
}

func (l *Layout) parse(b []byte) (c Car, ok bool) {
	if len(b) < l.size {
		return c, false
	}
	ok = true
	f := func(o int) float64 {
		v := float64(math.Float32frombits(binary.LittleEndian.Uint32(b[o:])))
		if math.IsNaN(v) || math.Abs(v) > 1e6 {
			ok = false
			return 0
		}
		return v
	}
	vec := func(o int) Vec { return Vec{f(o), f(o + 4), f(o + 8)} }
	c.RPM, c.CutRPM = math.Abs(f(l.rpm)*l.rpmScale), f(l.cutRPM)
	c.RevCut, c.Active = f(l.revCut) > 0, b[l.active] != 0
	c.Gas, c.Brake, c.Handbrake = f(l.gas), f(l.brake), f(l.handbrake)
	c.Gear = int(int32(binary.LittleEndian.Uint32(b[l.gear:]))) - 1
	c.Vel, c.Right, c.Fwd, c.Pos = vec(l.velocity), vec(l.right), vec(l.forward), vec(l.pos)
	for i := range c.Wheel {
		w := l.wheel0 + i*l.wheelSize
		c.Wheel[i] = math.Abs(f(w+l.wheelSpin) * f(w+l.wheelRadius))
		c.Ground[i] = binary.LittleEndian.Uint32(b[w+l.wheelLand:]) != 0
	}
	return c, ok && c.Gear >= -1 && c.Gear < 20
}

// ---------- Finding cars ----------

type memReader func(addr uint64, buf []byte) bool

func (r memReader) ptr(addr uint64) uint64 {
	var b [8]byte
	if !r(addr, b[:]) {
		return 0
	}
	return binary.LittleEndian.Uint64(b[:])
}

// listCars walks the physics manager's list of cars. ok is false when the
// address no longer holds a manager.
func (l *Layout) listCars(read memReader, base, manager uint64) (cars []uint64, ok bool) {
	if read.ptr(manager) != base+l.managerVT {
		return nil, false
	}
	seen := map[uint64]bool{}
	for p := read.ptr(manager + uint64(l.head)); p != 0 && len(cars) < 128 && !seen[p]; p = read.ptr(p + uint64(l.next)) {
		if read.ptr(p) != base+l.carVT {
			break
		}
		seen[p] = true
		cars = append(cars, p)
	}
	return cars, true
}

// ---------- Telling your car from everyone else's ----------

// Owner works out which car answers to this controller, by comparing how far
// the triggers are pressed with the gas and brake each car is being given.
type Owner struct {
	cars  map[uint64]*match
	mine  uint64
	worse float64
	last  float64
}

type match struct{ miss, seen float64 }

// Update is called with every active car and returns yours, or 0 if unsure.
func (o *Owner) Update(now float64, cars map[uint64]Car, brake, gas float64) uint64 {
	dt := clamp(now-o.last, 0, 0.1)
	o.last = now
	if o.cars == nil {
		o.cars = map[uint64]*match{}
	}
	for p := range o.cars {
		if _, ok := cars[p]; !ok {
			delete(o.cars, p)
		}
	}
	if _, ok := cars[o.mine]; !ok {
		o.mine, o.worse = 0, 0
	}
	if gas < 0.15 && brake < 0.15 {
		return o.mine // nothing pressed, nothing to learn
	}
	best, bestMiss := uint64(0), math.Inf(1)
	for p, c := range cars {
		m := o.cars[p]
		if m == nil {
			m = &match{miss: 1}
			o.cars[p] = m
		}
		// With automatic gears the game swaps the pedals in reverse.
		d := math.Min(math.Abs(c.Gas-gas)+math.Abs(c.Brake-brake), math.Abs(c.Gas-brake)+math.Abs(c.Brake-gas))
		m.miss += (math.Min(d, 1) - m.miss) * (1 - math.Exp(-dt/0.35))
		m.seen += dt
		if m.miss < bestMiss {
			best, bestMiss = p, m.miss
		}
	}
	if o.mine == 0 {
		if best != 0 && bestMiss < 0.35 && o.cars[best].seen > 0.25 {
			o.mine = best
		}
		return o.mine
	}
	// Change our mind only when another car has clearly been the better match.
	if best != o.mine && bestMiss+0.25 < o.cars[o.mine].miss {
		if o.worse += dt; o.worse > 1 {
			o.mine, o.worse = best, 0
		}
	} else {
		o.worse = 0
	}
	return o.mine
}

// ---------- What the car is doing ----------

// Motion is the state of the car that the effects are based on.
type Motion struct {
	Live  bool
	Speed float64 // m/s
	Spin  float64 // how much faster the driven tyres turn than the car moves, m/s
	Lock  bool    // front wheels locked while moving
	Rev   bool    // hitting the rev limiter
	Shift bool    // changed gear just now
	Air   bool    // no wheel touching the ground
	Hit   float64 // sudden sideways or forward jolt, m/s^2
	RPM   float64
	Gear  int
}

type sample struct {
	t        float64
	vel, pos Vec
}

// Tracker turns a stream of readings into Motion.
type Tracker struct {
	past       []sample
	last       Car
	lastChange float64
	started    bool
	muteUntil  float64
}

const (
	hitWindow = 0.04
	frozenFor = 0.35
)

func (k *Tracker) Update(now float64, c Car) Motion {
	m := Motion{Speed: c.Vel.length(), RPM: c.RPM, Gear: c.Gear}
	if !k.started {
		k.started, k.last, k.lastChange = true, c, now
	}
	if c.Vel != k.last.Vel || c.RPM != k.last.RPM || c.Wheel != k.last.Wheel || c.Pos != k.last.Pos {
		k.lastChange = now
	}
	m.Live = c.Active && now-k.lastChange < frozenFor
	if !m.Live {
		k.past, k.last = k.past[:0], c
		return m
	}

	if m.Shift = c.Gear != k.last.Gear && c.Gear > 0 && m.Speed > 2; m.Shift && k.last.Gear < 0 {
		m.Shift = false
	}

	// A respawn moves the car further than it could have driven.
	if n := len(k.past); n > 0 {
		p := k.past[n-1]
		fastest := math.Max(m.Speed, p.vel.length())
		if c.Pos.sub(p.pos).length() > fastest*(now-p.t+0.05)*1.5+1.5 {
			k.past = k.past[:0]
			k.muteUntil = now + 0.4
		}
	}
	if n := len(k.past); n == 0 || k.past[n-1].vel != c.Vel {
		k.past = append(k.past, sample{now, c.Vel, c.Pos})
	}
	for len(k.past) > 1 && now-k.past[1].t >= hitWindow {
		k.past = k.past[1:]
	}
	if p := k.past[0]; now-p.t >= hitWindow*0.5 && now > k.muteUntil {
		d := c.Vel.sub(p.vel)
		m.Hit = math.Hypot(d[0], d[2]) / math.Max(math.Min(now-p.t, 0.08), hitWindow)
	}

	front, rear := (c.Wheel[0]+c.Wheel[1])/2, (c.Wheel[2]+c.Wheel[3])/2
	m.Air = !c.Ground[0] && !c.Ground[1] && !c.Ground[2] && !c.Ground[3]
	m.Spin = math.Max(0, math.Max(front, rear)-m.Speed)
	m.Lock = m.Speed > 4 && !m.Air && math.Min(c.Wheel[0], c.Wheel[1]) < 0.35*m.Speed
	m.Rev = c.RevCut && (c.CutRPM < 1000 || c.RPM > c.CutRPM*0.7)
	k.last = c
	return m
}
