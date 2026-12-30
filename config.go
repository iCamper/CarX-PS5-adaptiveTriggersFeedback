package main

import (
	"fmt"
	"strconv"
	"strings"
)

// Config holds every setting. The defaults are the recommended feel.
type Config struct {
	Intensity                    float64 // multiplies every effect
	Brake, Throttle              float64
	Lock, Spin, Rev, Shift, Hits float64
	Air                          bool
	SpinStart, HitThreshold      float64
}

func defaultConfig() Config {
	return Config{
		Intensity: 1, Brake: 1, Throttle: 1, Lock: 1, Spin: 1, Rev: 1, Shift: 1, Hits: 1,
		Air: true, SpinStart: 3, HitThreshold: 28,
	}
}

// strength returns the settings with the overall intensity folded in.
func (c Config) strength() Config {
	for _, p := range []*float64{&c.Brake, &c.Throttle, &c.Lock, &c.Spin, &c.Rev, &c.Shift, &c.Hits} {
		*p *= c.Intensity
	}
	return c
}

// setting ties a name in the settings file and window to a Config field.
type setting struct {
	key, help string
	min, max  float64
	get       func(*Config) float64
	set       func(*Config, float64)
}

func num(key, help string, min, max float64, f func(*Config) *float64) setting {
	return setting{key, help, min, max,
		func(c *Config) float64 { return *f(c) },
		func(c *Config, v float64) { *f(c) = v }}
}

var settings = []setting{
	num("intensity", "Overall strength of everything. 0 = off, 0.5 = half, 1 = normal, 2 = double.", 0, 2, func(c *Config) *float64 { return &c.Intensity }),
	num("brake_resistance", "Strength of each effect, on the same scale.", 0, 2, func(c *Config) *float64 { return &c.Brake }),
	num("lockup_judder", "", 0, 2, func(c *Config) *float64 { return &c.Lock }),
	num("throttle_resistance", "", 0, 2, func(c *Config) *float64 { return &c.Throttle }),
	num("wheelspin_buzz", "", 0, 2, func(c *Config) *float64 { return &c.Spin }),
	num("rev_limiter", "", 0, 2, func(c *Config) *float64 { return &c.Rev }),
	num("shift_kick", "", 0, 2, func(c *Config) *float64 { return &c.Shift }),
	num("crash_kick", "", 0, 2, func(c *Config) *float64 { return &c.Hits }),
	{"slack_in_air", "Throttle goes slack while the car is in the air (1 = yes, 0 = no).", 0, 1,
		func(c *Config) float64 {
			if c.Air {
				return 1
			}
			return 0
		},
		func(c *Config, v float64) { c.Air = v != 0 }},
	num("wheelspin_start", "How much wheelspin (metres per second) starts the buzz. Lower = more sensitive.", 1, 12, func(c *Config) *float64 { return &c.SpinStart }),
	num("crash_threshold", "How hard a hit must be to shake the triggers. Lower = more sensitive.", 14, 80, func(c *Config) *float64 { return &c.HitThreshold }),
}

// Set changes one setting by name, keeping it in range.
func (c *Config) Set(key string, v float64) bool {
	if v != v {
		return false
	}
	for _, s := range settings {
		if s.key == key {
			s.set(c, clamp(v, s.min, s.max))
			return true
		}
	}
	return false
}

func (c Config) values() map[string]float64 {
	m := map[string]float64{}
	for _, s := range settings {
		m[s.key] = s.get(&c)
	}
	return m
}

func (c Config) render() string {
	var b strings.Builder
	b.WriteString("; DriftTriggers settings. The settings window writes this file.\r\n")
	b.WriteString("; You can also edit it here: saved changes apply within a second.\r\n")
	for _, s := range settings {
		if s.help != "" {
			fmt.Fprintf(&b, "\r\n; %s\r\n", s.help)
		}
		fmt.Fprintf(&b, "%-19s = %s\r\n", s.key, strconv.FormatFloat(s.get(&c), 'f', -1, 64))
	}
	return b.String()
}

func parseConfig(text string) Config {
	c := defaultConfig()
	for _, line := range strings.Split(strings.TrimPrefix(text, "\ufeff"), "\n") {
		if i := strings.IndexAny(line, ";#"); i >= 0 {
			line = line[:i]
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			if n, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
				c.Set(strings.ToLower(strings.TrimSpace(k)), n)
			}
		}
	}
	return c
}
