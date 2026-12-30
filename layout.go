package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
)

// CarX's physics lives in NativeCarX.dll, which exports small functions such
// as CX_CarGetRPM. Each one simply reads a value at a fixed distance from the
// start of a car. Those distances can change when the game updates, so rather
// than hard-coding them we read them out of the user's own copy of the file.
// Nothing here runs or changes the game's code.

// Layout says where each value sits inside a car or wheel.
type Layout struct {
	managerVT, carVT uint64 // markers at the start of the manager and each car
	head, next       int    // the manager's list of cars

	rpm                               int
	rpmScale                          float64
	cutRPM, revCut                    int
	gas, brake, handbrake             int
	gear, active                      int
	velocity, right, forward, pos     int
	wheel0, wheelSize                 int
	wheelSpin, wheelRadius, wheelLand int

	size int // bytes to read to cover all of the above
}

type library struct {
	raw     []byte
	secs    [][4]uint32 // address, size, file offset, file size
	exports map[string]uint32
}

func openLibrary(raw []byte) (l *library, err error) {
	defer func() {
		if recover() != nil {
			l, err = nil, fmt.Errorf("NativeCarX.dll is not in the expected format")
		}
	}()
	u16 := func(o uint32) uint32 { return uint32(binary.LittleEndian.Uint16(raw[o:])) }
	u32 := func(o uint32) uint32 { return binary.LittleEndian.Uint32(raw[o:]) }
	pe := u32(60)
	if string(raw[pe:pe+4]) != "PE\x00\x00" || u16(pe+24) != 0x20b {
		return nil, fmt.Errorf("NativeCarX.dll is not a 64-bit library")
	}
	l = &library{raw: raw, exports: map[string]uint32{}}
	for i := uint32(0); i < u16(pe+6); i++ {
		s := pe + 24 + u16(pe+20) + 40*i
		l.secs = append(l.secs, [4]uint32{u32(s + 12), u32(s + 8), u32(s + 20), u32(s + 16)})
	}
	dir := l.offset(u32(pe + 24 + 112))
	count, funcs, names, ords := u32(dir+24), l.offset(u32(dir+28)), l.offset(u32(dir+32)), l.offset(u32(dir+36))
	for i := uint32(0); i < count; i++ {
		s := raw[l.offset(u32(names+4*i)):]
		l.exports[string(s[:bytes.IndexByte(s, 0)])] = u32(funcs + 4*u16(ords+2*i))
	}
	return l, nil
}

func (l *library) offset(addr uint32) uint32 {
	for _, s := range l.secs {
		if addr >= s[0] && addr-s[0] < s[3] {
			return addr - s[0] + s[2]
		}
	}
	panic("address outside file")
}

// finder pulls numbers out of an exported function, noting the first failure.
type finder struct {
	l   *library
	err error
}

func (f *finder) fail(name string) {
	if f.err == nil {
		f.err = fmt.Errorf("could not read %s from NativeCarX.dll", name)
	}
}

func (f *finder) body(name string, n uint32) []byte {
	a, ok := f.l.exports["CX_"+name]
	if !ok {
		f.fail(name)
		return nil
	}
	o := f.l.offset(a)
	if o+n > uint32(len(f.l.raw)) {
		n = uint32(len(f.l.raw)) - o
	}
	return f.l.raw[o : o+n]
}

// after returns the 32-bit number that follows any of the byte patterns, for
// every match in order.
func (f *finder) after(name string, n uint32, patterns ...string) []int {
	b := f.body(name, n)
	var out []int
	for i := range b {
		for _, p := range patterns {
			if bytes.HasPrefix(b[i:], []byte(p)) && i+len(p)+4 <= len(b) {
				out = append(out, int(int32(binary.LittleEndian.Uint32(b[i+len(p):]))))
			}
		}
	}
	return out
}

func (f *finder) one(name string, n uint32, patterns ...string) int {
	v := f.after(name, n, patterns...)
	if len(v) == 0 || v[0] < 0 || v[0] > 0x40000 {
		f.fail(name)
		return 0
	}
	return v[0]
}

// address resolves an instruction that points at data relative to itself.
func (f *finder) address(name, pattern string) uint64 {
	b := f.body(name, 96)
	i := bytes.Index(b, []byte(pattern))
	if i < 0 || i+len(pattern)+4 > len(b) {
		f.fail(name)
		return 0
	}
	end := i + len(pattern) + 4
	return uint64(int64(f.l.exports["CX_"+name]) + int64(end) + int64(int32(binary.LittleEndian.Uint32(b[end-4:]))))
}

const loadFloat = "\xF3\x0F\x10\x81" // movss xmm0, [rcx+n]

// axis finds the direction vector a function multiplies the acceleration by.
func (f *finder) axis(name string) int {
	v := f.after(name, 48, "\xF3\x0F\x10\x81", "\xF3\x0F\x10\x89", "\xF3\x0F\x10\x91", "\xF3\x0F\x59\x81", "\xF3\x0F\x59\x89", "\xF3\x0F\x59\x91")
	sort.Ints(v)
	if len(v) != 6 || v[4] != v[3]+4 || v[5] != v[3]+8 {
		f.fail(name)
		return 0
	}
	return v[3]
}

func readLayout(raw []byte) (lay Layout, err error) {
	l, err := openLibrary(raw)
	if err != nil {
		return lay, err
	}
	defer func() {
		if recover() != nil {
			err = fmt.Errorf("NativeCarX.dll has changed too much to read")
		}
	}()
	f := &finder{l: l}

	lay.managerVT = f.address("CreateManager", "\x48\x8D\x05")
	lay.carVT = f.address("CreateCar", "\x48\x8D\x0D")
	lay.next = f.one("CreateCar", 112, "\x48\x89\x83")
	if b := f.body("CreateCar", 112); b != nil {
		if i := bytes.LastIndex(b, []byte("\x48\x89\x5F")); i >= 0 { // mov [rdi+n], rbx
			lay.head = int(b[i+3])
		} else {
			f.fail("CreateCar")
		}
	}

	lay.rpm = f.one("CarGetRPM", 16, loadFloat)
	if f.err == nil {
		at := f.address("CarGetRPM", "\xF3\x0F\x59\x05")
		lay.rpmScale = float64(math.Float32frombits(binary.LittleEndian.Uint32(raw[l.offset(uint32(at)):])))
	}
	lay.cutRPM = f.one("CarGetEngineCutRPM", 9, loadFloat)
	lay.revCut = f.one("CarIsRevCut", 16, "\x0F\x2F\x81")
	lay.gas = f.one("CarGetAccel", 9, loadFloat)
	lay.brake = f.one("CarGetBrake", 9, loadFloat)
	lay.handbrake = f.one("CarGetHandBrake", 9, loadFloat)
	lay.gear = f.one("CarGetGear", 9, "\x8B\x81")
	lay.active = f.one("CarGetActive", 12, "\x38\x81")

	v := f.after("CarGetSpeedMPS", 28, "\xF3\x0F\x10\x81", "\xF3\x0F\x10\x89", "\xF3\x0F\x10\x91")
	sort.Ints(v)
	if len(v) != 3 || v[1] != v[0]+4 || v[2] != v[0]+8 {
		f.fail("CarGetSpeedMPS")
	} else {
		lay.velocity = v[0]
	}
	lay.right = f.axis("CarGetSideAccel")
	lay.forward = f.axis("CarGetLongAccel")
	if lay.forward-lay.right != 32 {
		f.fail("the car's direction")
	}
	lay.pos = lay.right + 48 // fourth row of the same matrix

	lay.wheelSize = f.one("CarGetWheel", 40, "\x48\x69\xC8")
	lay.wheel0 = f.one("CarGetWheel", 40, "\x49\x8D\x80")
	lay.wheelSpin = f.one("WheelGetW", 9, loadFloat)
	lay.wheelRadius = f.one("WheelGetRadius", 9, loadFloat)
	lay.wheelLand = f.one("WheelHasPatch", 12, "\x39\x81")

	if f.err != nil {
		return lay, f.err
	}
	for _, o := range []int{lay.next + 8, lay.rpm + 4, lay.cutRPM + 4, lay.revCut + 4, lay.gas + 4, lay.brake + 4, lay.handbrake + 4,
		lay.gear + 4, lay.active + 1, lay.velocity + 12, lay.pos + 12,
		lay.wheel0 + 3*lay.wheelSize + max(lay.wheelSpin, lay.wheelRadius, lay.wheelLand) + 4} {
		lay.size = max(lay.size, o)
	}
	if lay.size > 1<<18 {
		return lay, fmt.Errorf("NativeCarX.dll gave sizes that make no sense")
	}
	return lay, nil
}
