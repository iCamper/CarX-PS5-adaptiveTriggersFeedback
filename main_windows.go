// DriftTriggers gives CarX Drift Racing Online (PC) adaptive triggers on a PS5 controller.
package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
)

var (
	start   = time.Now()
	logFile *os.File
)

func now() float64 { return time.Since(start).Seconds() }

func logf(f string, a ...any) {
	if logFile != nil {
		fmt.Fprintf(logFile, "%s %s\n", time.Now().Format("15:04:05"), fmt.Sprintf(f, a...))
	}
}

type pair struct{ l, r Effect }

// controller looks after the connection in the background, so a slow
// Bluetooth link never holds up the rest.
type controller struct {
	link  atomic.Pointer[string]
	err   atomic.Pointer[string]
	pedal atomic.Uint32
	want  atomic.Pointer[pair]
}

func text(p *atomic.Pointer[string]) string {
	if s := p.Load(); s != nil {
		return *s
	}
	return ""
}

func set(p *atomic.Pointer[string], s string) { p.Store(&s) }

func (c *controller) keepOpen() {
	for {
		p, err := openPad()
		if err != nil {
			why := ""
			if err != errNoPad {
				why = err.Error()
			}
			if why != "" && why != text(&c.err) {
				logf("controller: %s", why)
			}
			set(&c.err, why)
			time.Sleep(time.Second)
			continue
		}
		link := "USB"
		if p.bluetooth {
			link = "Bluetooth"
		}
		logf("controller: connected by %s (in %d, out %d)", link, p.inLen, p.outLen)
		set(&c.err, "")
		set(&c.link, link)

		stop, stopped := make(chan struct{}), make(chan struct{})
		go func() { c.sendLoop(p, stop); close(stopped) }()
		buf := make([]byte, p.inLen)
		for {
			n, err := p.read(buf)
			if err != nil {
				logf("controller: disconnected (%v)", err)
				break
			}
			if l, r, ok := pedals(buf[:n]); ok {
				c.pedal.Store(uint32(l*255+.5)<<8 | uint32(r*255+.5))
			}
		}
		set(&c.link, "")
		c.pedal.Store(0)
		close(stop)
		<-stopped
		p.close()
		time.Sleep(300 * time.Millisecond)
	}
}

// sendLoop sends changes promptly, plus a regular refresh in case Steam
// or the game cleared the triggers.
func (c *controller) sendLoop(p *Pad, stop chan struct{}) {
	gap := 8 * time.Millisecond
	if p.bluetooth {
		gap = 16 * time.Millisecond
	}
	tick := time.NewTicker(gap)
	defer tick.Stop()
	var last pair
	var at time.Time
	failed := false
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
		w := c.want.Load()
		if w == nil || (*w == last && time.Since(at) < 400*time.Millisecond) {
			continue
		}
		at = time.Now()
		err := p.send(w.l, w.r)
		if err == nil {
			last = *w
		} else if !failed {
			logf("controller: could not send an effect (%v)", err)
		}
		failed = err != nil
	}
}

type found struct {
	game     *Game
	managers []uint64
	took     time.Duration
}

func main() {
	if alreadyRunning() {
		messageBox("DriftTriggers is already open. Look for its window on the taskbar.")
		return
	}
	if wreckTriggersOpen() {
		messageBox("WreckTriggers is open and would fight over your controller. Close it, then open DriftTriggers again.")
		return
	}
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	logFile, _ = os.Create(filepath.Join(dir, "DriftTriggers.log"))
	logf("DriftTriggers %s", version)

	ui, err := newUI()
	if err != nil {
		messageBox("DriftTriggers could not start its settings window: " + err.Error())
		return
	}

	iniPath := filepath.Join(dir, "DriftTriggers.ini")
	cfg := defaultConfig()
	var iniTime time.Time
	loadINI := func() {
		st, err := os.Stat(iniPath)
		if err != nil || st.ModTime().Equal(iniTime) {
			return
		}
		if b, err := os.ReadFile(iniPath); err == nil {
			iniTime = st.ModTime()
			cfg = parseConfig(string(b))
		}
	}
	saveErr := false
	saveINI := func() {
		err := os.WriteFile(iniPath, []byte(cfg.render()), 0o644)
		if err != nil && !saveErr {
			logf("could not save settings: %v", err)
		}
		saveErr = err != nil
		if st, err := os.Stat(iniPath); err == nil {
			iniTime = st.ModTime()
		}
	}
	loadINI()
	if iniTime.IsZero() {
		saveINI()
	}

	ctl := &controller{}
	ctl.want.Store(&pair{effectOff(), effectOff()})
	go ctl.keepOpen()

	ended := make(chan struct{}, 1)
	openWindow(ui.url(), ended)

	var (
		game       *Game
		gameErr    string
		layout     Layout
		managers   []uint64 // possible physics managers
		cars       []uint64
		owner      Owner
		car        uint64
		track      Tracker
		feel       Feel
		scanning   bool
		scanDone   = make(chan found, 1)
		nextGame   float64
		nextScan   float64
		nextList   float64
		nextOwner  float64
		nextNote   float64
		notes      int
		nextCheck  float64
		nextState  float64
		saveAt     = math.Inf(1)
		trying     string
		tryStart   float64
		tryFeel    Feel
		buf        []byte
		triedOther bool
		quit       bool
	)
	forget := func() {
		managers, cars, car = nil, nil, 0
		owner, track, feel = Owner{}, Tracker{}, Feel{}
	}

	tick := time.NewTicker(time.Millisecond)
	for !quit {
		select {
		case <-ended:
			quit = true
		case c := <-ui.commands:
			switch c.Do {
			case "set":
				if cfg.Set(c.Key, c.Value) {
					saveAt = now() + 0.4
				}
			case "reset":
				cfg = defaultConfig()
				saveAt = now()
			case "try":
				trying, tryStart, tryFeel = c.Key, now(), Feel{}
			}
		case f := <-scanDone:
			scanning = false
			if f.game != game {
				break
			}
			managers = f.managers
			nextScan = now() + 5
			logf("scan: %d physics managers, %v", len(f.managers), f.took.Round(time.Millisecond))
		case <-tick.C:
		}
		t := now()

		if t >= saveAt {
			saveAt = math.Inf(1)
			saveINI()
		}
		if t >= nextCheck {
			nextCheck = t + 1
			if math.IsInf(saveAt, 1) {
				loadINI()
			}
			if game != nil && !game.running() {
				logf("game: closed")
				game = nil // handle left open: a scan may still be using it
				forget()
			}
			if ui.closed() {
				quit = true
			}
			// If the window never appeared, try the normal browser, then give up
			// rather than run unseen.
			if !ui.everOpened.Load() {
				if t > 25 && !triedOther {
					triedOther = true
					logf("window did not open, trying the default browser")
					openBrowser(ui.url())
				} else if t > 60 {
					ctl.want.Store(&pair{effectOff(), effectOff()})
					messageBox("DriftTriggers could not open its settings window. It needs Microsoft Edge, Chrome or another browser.")
					quit = true
				}
			}
		}
		if game == nil && t >= nextGame {
			nextGame = t + 2
			g, err := openGame()
			gameErr = ""
			if g != nil {
				var raw []byte
				if raw, err = os.ReadFile(g.library); err == nil {
					layout, err = readLayout(raw)
				}
			}
			if err != nil {
				if gameErr = err.Error(); g != nil {
					gameErr = "This version of CarX is not supported yet. " + gameErr
					nextGame = t + 15
				}
				logf("game: %s", gameErr)
			} else if g != nil {
				game = g
				buf = make([]byte, layout.size)
				nextScan = t
				logf("game: found, library at %x, %+v", g.base, layout)
			}
		}

		raw := ctl.pedal.Load()
		brake, gas := float64(raw>>8)/255, float64(raw&255)/255

		// Look for the physics manager, which exists for as long as the game runs.
		if game != nil && len(managers) == 0 && !scanning && t >= nextScan {
			scanning = true
			g, marker := game, binary.LittleEndian.AppendUint64(nil, game.base+layout.managerVT)
			go func() {
				began := time.Now()
				var good []uint64
				for _, h := range scanLabels(g.regions(), g.readSome, marker, func() bool { return !g.running() }) {
					if h%8 == 0 {
						good = append(good, h)
					}
				}
				scanDone <- found{g, good, time.Since(began)}
			}()
		}

		var m Motion
		if game != nil && len(managers) > 0 {
			if t >= nextList {
				nextList = t + 0.25
				cars = cars[:0]
				alive := managers[:0]
				for _, mgr := range managers {
					if list, ok := layout.listCars(game.read, game.base, mgr); ok {
						alive = append(alive, mgr)
						cars = append(cars, list...)
					}
				}
				if managers = alive; len(managers) == 0 {
					logf("physics manager gone, looking again")
					forget()
					nextScan = t + 1
				}
			}
			// Compare every car with the pedals 50 times a second, but read
			// our own on every pass.
			if len(cars) > 0 && t >= nextOwner {
				nextOwner = t + 0.02
				seen := map[uint64]Car{}
				for _, p := range cars {
					if game.read(p, buf) {
						if c, ok := layout.parse(buf); ok && c.Active {
							seen[p] = c
						}
					}
				}
				if who := owner.Update(t, seen, brake, gas); who != car {
					car, track, feel = who, Tracker{}, Feel{}
					logf("your car: %x (%d cars)", car, len(seen))
				}
			} else if len(cars) == 0 && car != 0 {
				car, owner = 0, Owner{}
			}
			if car != 0 && game.read(car, buf) && binary.LittleEndian.Uint64(buf) == game.base+layout.carVT {
				if c, ok := layout.parse(buf); ok {
					m = track.Update(t, c)
					// A short sample of the first few minutes, for bug reports.
					if m.Live && m.Speed > 3 && t >= nextNote && notes < 300 {
						nextNote = t + 1
						notes++
						logf("drive: %.0f km/h, %.0f/%.0f rpm, gear %d, tyres %.0f, ground %v, spin %.1f, hit %.0f, limiter %v, lock %v, gas %.2f/%.2f, brake %.2f/%.2f",
							m.Speed*3.6, c.RPM, c.CutRPM, c.Gear, c.Wheel, c.Ground, m.Spin, m.Hit, m.Rev, m.Lock, gas, c.Gas, brake, c.Brake)
					}
				}
			}
		}

		l, r := effectOff(), effectOff()
		if game != nil {
			l, r, _ = feel.Update(t, m, brake, gas, cfg)
		}
		if trying != "" {
			ok := false
			if l, r, ok = preview(trying, &tryFeel, t-tryStart, brake, gas, cfg); !ok {
				trying = ""
			}
		}
		if w := ctl.want.Load(); w.l != l || w.r != r {
			ctl.want.Store(&pair{l, r})
		}

		if t >= nextState {
			nextState = t + 0.08
			ui.publish(State{
				Pad: text(&ctl.link), PadError: text(&ctl.err),
				Game: game != nil, GameErr: gameErr, Car: car != 0, Live: m.Live, RPM: int(m.RPM/50) * 50, Gear: m.Gear,
				Kmh: int(m.Speed*3.6 + .5), Brake: brake, Gas: gas,
				Left: l.view(), Right: r.view(), Trying: trying, SaveErr: saveErr,
				Config: cfg.values(),
			})
		}
	}

	if !math.IsInf(saveAt, 1) {
		saveINI()
	}
	ctl.want.Store(&pair{effectOff(), effectOff()})
	time.Sleep(150 * time.Millisecond) // let the triggers go loose
	logf("closed")
}
