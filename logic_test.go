package main

import (
	"encoding/binary"
	"math"
	"math/rand"
	"os"
	"testing"
)

// A made-up layout, so the tests need no game files.
var testLayout = Layout{managerVT: 0x100, carVT: 0x200, head: 24, next: 600, rpm: 16, rpmScale: 60 / (2 * math.Pi), cutRPM: 20, revCut: 24,
	gas: 28, brake: 32, handbrake: 36, gear: 40, active: 44, velocity: 48, right: 64, forward: 96, pos: 112,
	wheel0: 128, wheelSize: 64, wheelSpin: 0, wheelRadius: 4, wheelLand: 8, size: 640}

func (c Car) bytes(l Layout) []byte {
	b := make([]byte, l.size)
	f := func(o int, v float64) { binary.LittleEndian.PutUint32(b[o:], math.Float32bits(float32(v))) }
	v := func(o int, x Vec) { f(o, x[0]); f(o+4, x[1]); f(o+8, x[2]) }
	f(l.rpm, c.RPM/l.rpmScale)
	f(l.cutRPM, c.CutRPM)
	if c.RevCut {
		f(l.revCut, .05)
	}
	f(l.gas, c.Gas)
	f(l.brake, c.Brake)
	binary.LittleEndian.PutUint32(b[l.gear:], uint32(int32(c.Gear+1)))
	if c.Active {
		b[l.active] = 1
	}
	v(l.velocity, c.Vel)
	v(l.right, c.Right)
	v(l.forward, c.Fwd)
	v(l.pos, c.Pos)
	for i := range c.Wheel {
		w := l.wheel0 + i*l.wheelSize
		f(w+l.wheelSpin, c.Wheel[i]/.3)
		f(w+l.wheelRadius, .3)
		if c.Ground[i] {
			b[w+l.wheelLand] = 1
		}
	}
	return b
}

func car(speed float64) Car {
	g := true
	return Car{RPM: 5000, CutRPM: 8000, Active: true, Gear: 3, Vel: Vec{0, 0, speed}, Fwd: Vec{0, 0, 1}, Right: Vec{1, 0, 0},
		Wheel: [4]float64{speed, speed, speed, speed}, Ground: [4]bool{g, g, g, g}}
}

func TestParse(t *testing.T) {
	c := car(20)
	c.Gear, c.RevCut, c.Gas = -1, true, .5
	got, ok := testLayout.parse(c.bytes(testLayout))
	if !ok || got.Gear != -1 || !got.RevCut || got.Gas != .5 || math.Abs(got.RPM-5000) > 1 || math.Abs(got.Wheel[2]-20) > .01 || got.Vel != c.Vel {
		t.Fatalf("%+v", got)
	}
	bad := c.bytes(testLayout)
	binary.LittleEndian.PutUint32(bad[testLayout.velocity:], 0x7FC00000)
	if _, ok := testLayout.parse(bad); ok {
		t.Fatal("accepted garbage")
	}
}

// drive runs physics at 100 steps a second, read at an uneven 300-500 a second.
func drive(secs, brake, gas float64, step func(t float64, c *Car)) map[string]int {
	var k Tracker
	var f Feel
	rng := rand.New(rand.NewSource(1))
	out := map[string]int{}
	c := car(0)
	t, next := 1.0, 1.0
	for t < 1+secs {
		for next <= t {
			old := c.Vel
			step(next-1, &c)
			for i := range c.Pos {
				c.Pos[i] += (old[i] + c.Vel[i]) / 200
			}
			c.RPM += rng.Float64() - .5
			next += .01
		}
		_, _, l := f.Update(t, k.Update(t, c), brake, gas, defaultConfig())
		out[l]++
		t += .002 + .0013*rng.Float64()
	}
	return out
}

func only(t *testing.T, got map[string]int, want ...string) {
	t.Helper()
	t.Log(got)
	allowed := map[string]bool{"driving": true}
	for _, w := range want {
		allowed[w] = true
		if got[w] == 0 {
			t.Errorf("never felt %q", w)
		}
	}
	for g := range got {
		if !allowed[g] {
			t.Errorf("unexpected %q", g)
		}
	}
}

func set4(c *Car, v float64) { c.Wheel = [4]float64{v, v, v, v} }

func TestDriving(t *testing.T) {
	// Hard acceleration, then steady speed, with grip.
	only(t, drive(5, 0, 1, func(t float64, c *Car) {
		v := math.Min(60, 14*t)
		c.Vel = Vec{0, 0, v}
		set4(c, v+1)
	}))
	// Linked drifts: car swings side to side, rear wheels spinning, front rolling.
	only(t, drive(8, 0, .8, func(t float64, c *Car) {
		a := .9 * math.Sin(1.2*t)
		c.Vel = Vec{18 * math.Sin(a), 0, 18 * math.Cos(a)}
		c.Wheel = [4]float64{17, 17, 28, 28}
	}), "wheelspin")
	// Hard braking with and without locked fronts.
	stop := func(lock bool) func(float64, *Car) {
		return func(t float64, c *Car) {
			v := math.Max(5, 35-11*t)
			c.Vel = Vec{0, 0, v}
			set4(c, v*.93)
			if lock {
				c.Wheel[0], c.Wheel[1] = 0, 0
			}
		}
	}
	only(t, drive(2.5, 1, 0, stop(false)))
	only(t, drive(2.5, 1, 0, stop(true)), "wheels locked")
	// Handbrake turn: rears locked, foot off the brake.
	only(t, drive(2, 0, 0, func(t float64, c *Car) { c.Vel = Vec{0, 0, 20}; c.Wheel = [4]float64{20, 20, 0, 0} }))
	// Rev limiter cutting in and out.
	only(t, drive(3, 0, 1, func(t float64, c *Car) {
		c.Vel = Vec{0, 0, 20}
		set4(c, 20)
		c.RPM, c.RevCut = 7900, t > 1 && math.Mod(t, .06) < .03
	}), "rev limiter")
	only(t, drive(3, 0, 1, func(t float64, c *Car) {
		c.Vel = Vec{0, 0, 20}
		set4(c, 20)
		c.Gear = 2 + int(t/1.4)
	}), "gear change")
}

func TestCrashJumpRespawnPause(t *testing.T) {
	only(t, drive(3, 0, .5, func(t float64, c *Car) {
		c.Vel = Vec{0, 0, 25}
		if t > 1.5 {
			c.Vel = Vec{4, 0, 9}
		}
		set4(c, c.Vel.length())
	}), "crash")
	only(t, drive(4, 0, .5, func(t float64, c *Car) {
		c.Vel = Vec{0, 0, 25}
		up := !(t > 1.5 && t < 2.3)
		c.Ground = [4]bool{up, up, up, up}
		if !up {
			c.Vel[1] = 4 - 9.8*(t-1.5)
		}
		set4(c, 25)
	}), "airborne", "landing")
	only(t, drive(3, 0, 0, func(t float64, c *Car) {
		c.Vel = Vec{0, 0, 30}
		if t > 1.5 {
			c.Vel = Vec{}
		}
		if math.Abs(t-1.5) < .006 {
			c.Pos = Vec{500, 2, -300}
		}
		set4(c, c.Vel.length())
	}))
	// Paused mid-drift: the buzz must stop.
	var k Tracker
	var f Feel
	c := car(20)
	c.Wheel[2], c.Wheel[3] = 35, 35
	for i := 0; i < 500; i++ {
		if i < 200 {
			c.RPM++
		}
		_, r, l := f.Update(float64(i)*.005, k.Update(float64(i)*.005, c), 0, 1, defaultConfig())
		if i == 190 && l != "wheelspin" || i == 499 && r[0] == 0x26 {
			t.Fatal(i, l)
		}
	}
}

func TestOwner(t *testing.T) {
	// Five drifting cars online; ours is C, seen 30 ms late through a curve.
	var o Owner
	press := func(who, tt float64) float64 { return clamp(.5+.7*math.Sin(tt*(1.3+who*.37)+who), 0, 1) }
	for i := 0; i < 1500; i++ {
		tt := float64(i) * .02
		cars := map[uint64]Car{}
		for w := 1; w <= 5; w++ {
			lag := tt - .03
			cars[uint64(w)] = Car{Gas: math.Pow(press(float64(w), lag), 1.2), Active: true}
		}
		got := o.Update(tt, cars, 0, press(3, tt))
		if i > 250 && got != 3 {
			t.Fatal("wrong car at", tt, got)
		}
	}
	// Our car is replaced; another player's idle car must not be picked.
	for i := 0; i < 200; i++ {
		if got := o.Update(30+float64(i)*.02, map[uint64]Car{9: {}}, 0, 1); got != 0 {
			t.Fatal("picked someone else's car")
		}
	}
	// Automatic gears swap the pedals in reverse.
	o = Owner{}
	got := uint64(0)
	for i := 0; i < 100; i++ {
		got = o.Update(float64(i)*.02, map[uint64]Car{4: {Gas: 1}, 5: {Brake: .1}}, 1, 0)
	}
	if got != 4 {
		t.Fatal("reverse", got)
	}
}

func TestListCars(t *testing.T) {
	mem := map[uint64]uint64{0x1000: 0x7100, 0x1018: 0x2000, 0x2000: 0x7200, 0x2258: 0x3000, 0x3000: 0x7200}
	read := memReader(func(a uint64, b []byte) bool { binary.LittleEndian.PutUint64(b, mem[a]); return true })
	l, ok := testLayout.listCars(read, 0x7000, 0x1000)
	if !ok || len(l) != 2 || l[1] != 0x3000 {
		t.Fatal(l, ok)
	}
	mem[0x3258] = 0x2000 // a loop must not hang
	if l, _ := testLayout.listCars(read, 0x7000, 0x1000); len(l) != 2 {
		t.Fatal(l)
	}
	if _, ok := testLayout.listCars(read, 0x7000, 0x2000); ok {
		t.Fatal("accepted a car as the manager")
	}
}

// TestRealLibrary checks a real NativeCarX.dll:
//
//	NATIVECARX=path go test -run TestRealLibrary -v
func TestRealLibrary(t *testing.T) {
	p := os.Getenv("NATIVECARX")
	if p == "" {
		t.Skip("set NATIVECARX to the path of the game's NativeCarX.dll")
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	l, err := readLayout(raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v", l)
}

func TestBadLibrary(t *testing.T) {
	for _, b := range [][]byte{nil, []byte("hello"), make([]byte, 5000)} {
		if _, err := readLayout(b); err == nil {
			t.Fatal("accepted a bad file")
		}
	}
}

func TestConfig(t *testing.T) {
	if parseConfig(defaultConfig().render()) != defaultConfig() {
		t.Fatal("settings do not survive a save")
	}
	c := parseConfig("\ufeffbrake_resistance=99\r\nwheelspin_buzz = junk\r\nrev_limiter = 0.5 ; me\r\n")
	if c.Brake != 2 || c.Spin != 1 || c.Rev != .5 || parseConfig(c.render()) != c {
		t.Fatal(c)
	}
}

func TestPreviews(t *testing.T) {
	for _, s := range settings[:8] {
		for _, power := range []float64{0, 1} {
			c, f, some := defaultConfig(), Feel{}, false
			c.Intensity = power
			i := 0
			for ; i < 5000; i++ {
				l, r, ok := preview(s.key, &f, float64(i)/200, 0, 0, c)
				if !ok {
					break
				}
				some = some || l != effectOff() || r != effectOff()
			}
			if some != (power > 0) || i == 5000 || i == 0 {
				t.Fatal(s.key, power, some, i)
			}
		}
	}
}

func TestReports(t *testing.T) {
	u, b := buildReport(false, effectOff(), effectOff()), buildReport(true, effectOff(), effectOff())
	if u[0] != 2 || u[1] != 0x0C || u[2] != 0 || u[11] != 5 || u[22] != 5 || len(b) != 78 || b[0] != 0x31 || b[2] != 0x0C || b[12] != 5 || b[23] != 5 {
		t.Fatalf("% x\n% x", u, b)
	}
	if e := resist(flat(5, 8)); e != (Effect{0x21, 0xE0, 0x03, 0, 0x80, 0xFF, 0x3F}) {
		t.Fatalf("% x", e)
	}
}
